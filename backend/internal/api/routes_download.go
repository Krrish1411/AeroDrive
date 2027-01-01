package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/krrish1411/aerodrive/backend/internal/engine"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

// handleCancelTransfer aborts an in-flight upload/download job (Finding #8).
func (s *Server) handleCancelTransfer(w http.ResponseWriter, r *http.Request) {
	jobID := strings.TrimSpace(r.PathValue("jobId"))
	if jobID == "" {
		writeError(w, http.StatusBadRequest, "MISSING_JOB_ID", "Transfer job ID is required.")
		return
	}
	s.transfersMu.Lock()
	entry, ok := s.activeTransfers[jobID]
	if ok {
		delete(s.activeTransfers, jobID)
	}
	s.transfersMu.Unlock()

	s.pauseGate.ResumeJob(jobID)
	if ok && entry.cancel != nil {
		entry.cancel()
	}
	s.hub.Broadcast("transfer.progress", map[string]any{
		"job_id": jobID,
		"phase":  "cancelled",
		"status": "cancelled",
	})
	s.ramPurger.PurgeNow(false)
	writeJSON(w, http.StatusOK, map[string]any{
		"cancelled": true,
		"active":    ok,
		"job_id":    jobID,
	})
}

// handleDownloadToDisk streams a file directly to the user's Downloads folder on desktop (Finding #19).
func (s *Server) handleDownloadToDisk(w http.ResponseWriter, r *http.Request) {
	if s.blobFetcher == nil {
		writeError(w, http.StatusServiceUnavailable, "DOWNLOAD_NOT_CONFIGURED", "Blob fetcher is not configured.")
		return
	}
	s.ramPurger.Touch()
	var body struct {
		Drive  string `json:"drive"`
		NodeID string `json:"node_id"`
		JobID  string `json:"job_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid download request.")
		return
	}
	if body.Drive == "" {
		body.Drive = "normal"
	}
	s.touchVaultActivity(body.Drive)
	jobID := strings.TrimSpace(body.JobID)
	if jobID == "" {
		jobID = "dl-" + uuid.NewString()
	}

	var masterKey []byte
	var err error
	if body.Drive == "vault" {
		if s.vaultKeyFn == nil {
			writeError(w, http.StatusLocked, "ERR_VAULT_LOCKED", "Vault is locked.")
			return
		}
		masterKey, err = s.vaultKeyFn()
		if err != nil {
			writeError(w, http.StatusLocked, "ERR_VAULT_LOCKED", "Vault is locked.")
			return
		}
	}

	db, ok := s.resolveDriveDB(w, body.Drive)
	if !ok {
		clear(masterKey)
		return
	}
	node, err := vfs.GetNode(r.Context(), db, body.NodeID)
	if err != nil {
		clear(masterKey)
		if errors.Is(err, vfs.ErrNodeNotFound) {
			writeError(w, http.StatusNotFound, "NODE_NOT_FOUND", "File not found.")
			return
		}
		writeError(w, http.StatusInternalServerError, "DOWNLOAD_LOOKUP_FAILED", err.Error())
		return
	}

	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		clear(masterKey)
		writeError(w, http.StatusInternalServerError, "DOWNLOAD_DIR_FAILED", "Could not locate home directory.")
		return
	}
	dlDir := filepath.Join(home, "Downloads", "AeroDrive")
	if err := os.MkdirAll(dlDir, 0o755); err != nil {
		clear(masterKey)
		writeError(w, http.StatusInternalServerError, "DOWNLOAD_DIR_FAILED", err.Error())
		return
	}

	safeName := filepath.Base(strings.TrimSpace(node.Name))
	if safeName == "" || safeName == "." || safeName == ".." {
		safeName = "aerodrive-download"
	}
	target, tmpPath, reservedFile, rErr := reserveDownloadPath(dlDir, safeName)
	if rErr != nil {
		clear(masterKey)
		writeError(w, http.StatusInternalServerError, "DOWNLOAD_FILE_FAILED", rErr.Error())
		return
	}
	parentCtx := s.baseCtx
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	dlCtx, cancel := context.WithCancel(parentCtx)
	s.registerDriveTransferCancel(jobID, body.Drive, cancel)

	emitProgress := func(done int64, speedBps int64, status string, errMsg string) {
		payload := map[string]any{
			"job_id":      jobID,
			"name":        filepath.Base(target),
			"drive":       body.Drive,
			"direction":   "download",
			"bytes_done":  done,
			"bytes_total": node.SizeBytes,
			"speed_bps":   speedBps,
			"parts_done":  0,
			"parts_total": 1,
			"phase":       status,
			"status":      status,
		}
		if status == "completed" {
			payload["parts_done"] = 1
		}
		if errMsg != "" {
			payload["error"] = errMsg
			payload["error_msg"] = errMsg
		}
		s.hub.Broadcast("transfer.progress", payload)
	}
	emitProgress(0, 0, "running", "")

	go func() {
		defer func() {
			clear(masterKey)
			cancel()
			s.unregisterTransferCancel(jobID)
			s.ramPurger.PurgeNow(false)
		}()
		f := reservedFile
		var offset int64
		remaining := node.SizeBytes
		startTime := time.Now()
		lastEmit := time.Time{}
		for remaining > 0 {
			if pErr := s.pauseGate.WaitIfPaused(dlCtx, jobID, func(paused bool) {
				if paused {
					emitProgress(offset, 0, "paused", "")
				} else {
					emitProgress(offset, 0, "running", "")
				}
			}); pErr != nil {
				_ = f.Close()
				_ = os.Remove(tmpPath)
				if errors.Is(pErr, context.Canceled) || dlCtx.Err() == context.Canceled {
					emitProgress(offset, 0, "cancelled", "")
				} else {
					emitProgress(offset, 0, "failed", pErr.Error())
				}
				return
			}
			chunkLen := int64(engine.ChunkSize)
			if remaining < chunkLen {
				chunkLen = remaining
			}
			chunk, rErr := engine.ReadNodeRangeDB(dlCtx, db, node, s.blobFetcher, masterKey, offset, chunkLen)
			if rErr != nil || len(chunk) == 0 {
				_ = f.Close()
				_ = os.Remove(tmpPath)
				msg := "empty response from Telegram"
				status := "failed"
				if rErr != nil {
					msg = rErr.Error()
					if errors.Is(rErr, context.Canceled) || dlCtx.Err() == context.Canceled {
						status = "cancelled"
					}
				}
				emitProgress(offset, 0, status, msg)
				return
			}
			_, wErr := f.Write(chunk)
			n := int64(len(chunk))
			clear(chunk)
			if wErr != nil {
				_ = f.Close()
				_ = os.Remove(tmpPath)
				emitProgress(offset, 0, "failed", wErr.Error())
				return
			}
			offset += n
			remaining -= n
			if now := time.Now(); remaining == 0 || now.Sub(lastEmit) >= 250*time.Millisecond {
				s.touchVaultActivity(body.Drive)
				elapsed := now.Sub(startTime).Seconds()
				var speed int64
				if elapsed > 0.05 {
					speed = int64(float64(offset) / elapsed)
				}
				emitProgress(offset, speed, "running", "")
				lastEmit = now
			}
		}
		if sErr := f.Sync(); sErr != nil {
			_ = f.Close()
			_ = os.Remove(tmpPath)
			emitProgress(offset, 0, "failed", sErr.Error())
			return
		}
		if cErr := f.Close(); cErr != nil {
			_ = os.Remove(tmpPath)
			emitProgress(offset, 0, "failed", cErr.Error())
			return
		}
		if rErr := os.Rename(tmpPath, target); rErr != nil {
			_ = os.Remove(tmpPath)
			emitProgress(offset, 0, "failed", rErr.Error())
			return
		}
		emitProgress(offset, 0, "completed", "")
	}()

	writeJSON(w, http.StatusAccepted, map[string]any{
		"job_id":     jobID,
		"saved_path": target,
		"name":       filepath.Base(target),
		"queued":     true,
	})
}

var downloadReserveMu sync.Mutex

func reserveDownloadPath(dir, name string) (finalPath, tmpPath string, f *os.File, err error) {
	downloadReserveMu.Lock()
	defer downloadReserveMu.Unlock()

	tryReserve := func(candidate string) (string, string, *os.File, bool) {
		if _, err := os.Stat(candidate); !os.IsNotExist(err) {
			return "", "", nil, false
		}
		tp := candidate + ".part"
		if _, err := os.Stat(tp); !os.IsNotExist(err) {
			return "", "", nil, false
		}
		hf, oErr := os.OpenFile(tp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if oErr != nil {
			return "", "", nil, false
		}
		return candidate, tp, hf, true
	}

	if fp, tp, hf, ok := tryReserve(filepath.Join(dir, name)); ok {
		return fp, tp, hf, nil
	}
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 1; i < 1000; i++ {
		if fp, tp, hf, ok := tryReserve(filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, i, ext))); ok {
			return fp, tp, hf, nil
		}
	}
	tsCand := filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, time.Now().UnixMilli(), ext))
	tp := tsCand + ".part"
	hf, oErr := os.OpenFile(tp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if oErr != nil {
		return "", "", nil, oErr
	}
	return tsCand, tp, hf, nil
}
