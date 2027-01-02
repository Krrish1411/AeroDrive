package api

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/krrish1411/aerodrive/backend/internal/engine"
)

func (s *Server) handleDownloadBatch(w http.ResponseWriter, r *http.Request) {
	if s.blobFetcher == nil {
		writeError(w, http.StatusServiceUnavailable, "DOWNLOAD_NOT_CONFIGURED", "Blob fetcher is not configured.")
		return
	}
	s.ramPurger.Touch()
	var body struct {
		Drive   string   `json:"drive"`
		NodeIDs []string `json:"node_ids"`
		Mode    string   `json:"mode"`
		JobID   string   `json:"job_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid batch download request.")
		return
	}
	if len(body.NodeIDs) == 0 {
		writeError(w, http.StatusBadRequest, "MISSING_NODES", "Select at least one file or folder.")
		return
	}
	if body.Drive == "" {
		body.Drive = "normal"
	}
	s.touchVaultActivity(body.Drive)
	if body.Mode != "individual" {
		body.Mode = "zip"
	}
	jobID := strings.TrimSpace(body.JobID)
	if jobID == "" {
		jobID = "dlb-" + uuid.NewString()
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
	items, totalBytes, firstLabel, err := expandDownloadNodes(r.Context(), db, body.NodeIDs)
	if err != nil {
		clear(masterKey)
		writeError(w, http.StatusInternalServerError, "DOWNLOAD_EXPAND_FAILED", err.Error())
		return
	}
	if len(items) == 0 {
		clear(masterKey)
		writeError(w, http.StatusBadRequest, "EMPTY_FOLDER", "Selected folder(s) contain no files.")
		return
	}

	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		clear(masterKey)
		writeError(w, http.StatusInternalServerError, "DOWNLOAD_DIR_FAILED", "Could not locate home directory.")
		return
	}
	dlDir := filepath.Join(home, "Downloads", "AeroDrive")
	if err := os.MkdirAll(dlDir, 0o700); err != nil {
		clear(masterKey)
		writeError(w, http.StatusInternalServerError, "DOWNLOAD_DIR_FAILED", err.Error())
		return
	}

	label := firstLabel
	if len(body.NodeIDs) > 1 {
		label = fmt.Sprintf("AeroDrive_%d_items", len(items))
	}
	if label == "" {
		label = "AeroDrive_Download"
	}

	parentCtx := s.baseCtx
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	if body.Mode == "individual" {
		jobSpecs := s.startIndividualBatchDownloads(parentCtx, db, body.Drive, dlDir, items, masterKey)
		writeJSON(w, http.StatusAccepted, map[string]any{
			"job_id": jobID,
			"name":   "AeroDrive",
			"files":  len(items),
			"queued": true,
			"jobs":   jobSpecs,
		})
		return
	}

	target, tmpPath, reservedFile, rErr := reserveDownloadPath(dlDir, label+".zip")
	if rErr != nil {
		clear(masterKey)
		writeError(w, http.StatusInternalServerError, "DOWNLOAD_FILE_FAILED", rErr.Error())
		return
	}
	dlCtx, cancel := context.WithCancel(parentCtx)
	s.registerDriveTransferCancel(jobID, body.Drive, cancel)

	startTime := time.Now()
	lastEmit := time.Time{}
	var bytesDone int64
	emit := func(name string, doneParts int, status, errMsg string) {
		elapsed := time.Since(startTime).Seconds()
		var speed int64
		if elapsed > 0.05 && status == "running" {
			speed = int64(float64(bytesDone) / elapsed)
		}
		p := map[string]any{
			"job_id": jobID, "name": name, "drive": body.Drive,
			"direction": "download", "target": "disk", "bytes_done": bytesDone, "bytes_total": totalBytes,
			"speed_bps": speed, "parts_done": doneParts, "parts_total": len(items),
			"phase": status, "status": status,
		}
		if errMsg != "" {
			p["error"] = errMsg
		}
		s.hub.Broadcast("transfer.progress", p)
	}
	emit(filepath.Base(target), 0, "running", "")

	go func() {
		defer func() {
			clear(masterKey)
			cancel()
			s.unregisterTransferCancel(jobID)
			s.ramPurger.PurgeNow(false)
		}()
		f := reservedFile
		zw := zip.NewWriter(f)
		for i, item := range items {
			hdr := &zip.FileHeader{Name: filepath.ToSlash(item.relPath), Method: zipMethodForCategory(item.node.Category), Modified: time.Now()}
			fw, cErr := zw.CreateHeader(hdr)
			if cErr != nil {
				_ = zw.Close(); _ = f.Close(); _ = os.Remove(tmpPath)
				emit(filepath.Base(target), i, "failed", cErr.Error())
				return
			}
			var off int64
			rem := item.node.SizeBytes
			for rem > 0 {
				if pErr := s.pauseGate.WaitIfPaused(dlCtx, jobID, func(paused bool) {
					if paused {
						emit(filepath.Base(target), i, "paused", "")
					} else {
						emit(filepath.Base(target), i, "running", "")
					}
				}); pErr != nil {
					_ = zw.Close(); _ = f.Close(); _ = os.Remove(tmpPath)
					if errors.Is(pErr, context.Canceled) || dlCtx.Err() == context.Canceled {
						emit(filepath.Base(target), i, "cancelled", "")
						runtime.GC()
					} else {
						emit(filepath.Base(target), i, "failed", pErr.Error())
					}
					return
				}
				cl := int64(engine.ChunkSize)
				if rem < cl {
					cl = rem
				}
				chunk, rErr := engine.ReadNodeRangeDB(dlCtx, db, item.node, s.blobFetcher, masterKey, off, cl)
				if rErr != nil || len(chunk) == 0 {
					_ = zw.Close(); _ = f.Close(); _ = os.Remove(tmpPath)
					if rErr != nil && (errors.Is(rErr, context.Canceled) || dlCtx.Err() == context.Canceled) {
						emit(filepath.Base(target), i, "cancelled", "")
						runtime.GC()
						return
					}
					msg := "empty response from Telegram"
					if rErr != nil {
						msg = rErr.Error()
					}
					emit(filepath.Base(target), i, "failed", msg)
					return
				}
				_, wErr := fw.Write(chunk)
				n := int64(len(chunk))
				clear(chunk)
				if wErr != nil {
					_ = zw.Close(); _ = f.Close(); _ = os.Remove(tmpPath)
					emit(filepath.Base(target), i, "failed", wErr.Error())
					return
				}
				off += n
				rem -= n
				bytesDone += n
				if now := time.Now(); now.Sub(lastEmit) >= 250*time.Millisecond {
					s.touchVaultActivity(body.Drive)
					emit(filepath.Base(target), i, "running", "")
					lastEmit = now
				}
			}
		}
		if cErr := zw.Close(); cErr != nil {
			_ = f.Close()
			_ = os.Remove(tmpPath)
			emit(filepath.Base(target), len(items), "failed", cErr.Error())
			return
		}
		if sErr := f.Sync(); sErr != nil {
			_ = f.Close()
			_ = os.Remove(tmpPath)
			emit(filepath.Base(target), len(items), "failed", sErr.Error())
			return
		}
		if cErr := f.Close(); cErr != nil {
			_ = os.Remove(tmpPath)
			emit(filepath.Base(target), len(items), "failed", cErr.Error())
			return
		}
		if rErr := os.Rename(tmpPath, target); rErr != nil {
			_ = os.Remove(tmpPath)
			emit(filepath.Base(target), len(items), "failed", rErr.Error())
			return
		}
		emit(filepath.Base(target), len(items), "completed", "")
	}()

	writeJSON(w, http.StatusAccepted, map[string]any{
		"job_id":     jobID,
		"saved_path": target,
		"name":       filepath.Base(target),
		"files":      len(items),
		"queued":     true,
	})
}
