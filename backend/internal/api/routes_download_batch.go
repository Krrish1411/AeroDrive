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
	defer s.ramPurger.PurgeNow(false)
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
		defer clear(masterKey)
	}

	db, ok := s.resolveDriveDB(w, body.Drive)
	if !ok {
		return
	}
	items, totalBytes, firstLabel, err := expandDownloadNodes(r.Context(), db, body.NodeIDs)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DOWNLOAD_EXPAND_FAILED", err.Error())
		return
	}
	if len(items) == 0 {
		writeError(w, http.StatusBadRequest, "EMPTY_FOLDER", "Selected folder(s) contain no files.")
		return
	}

	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		writeError(w, http.StatusInternalServerError, "DOWNLOAD_DIR_FAILED", "Could not locate home directory.")
		return
	}
	dlDir := filepath.Join(home, "Downloads")
	if err := os.MkdirAll(dlDir, 0o755); err != nil {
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

	dlCtx, cancel := context.WithCancel(r.Context())
	s.registerTransferCancel(jobID, cancel)
	defer func() {
		cancel()
		s.unregisterTransferCancel(jobID)
	}()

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
			"direction": "download", "bytes_done": bytesDone, "bytes_total": totalBytes,
			"speed_bps": speed, "parts_done": doneParts, "parts_total": len(items),
			"phase": status, "status": status,
		}
		if errMsg != "" {
			p["error"] = errMsg
		}
		s.hub.Broadcast("transfer.progress", p)
	}

	streamNodeTo := func(item batchDownloadItem, idx int, displayName string, writeFn func([]byte) error) error {
		var off int64
		rem := item.node.SizeBytes
		for rem > 0 {
			if pErr := s.pauseGate.WaitIfPaused(dlCtx, jobID, func(paused bool) {
				if paused {
					emit(displayName, idx, "paused", "")
				} else {
					emit(displayName, idx, "running", "")
				}
			}); pErr != nil {
				return pErr
			}
			cl := int64(engine.ChunkSize)
			if rem < cl {
				cl = rem
			}
			chunk, rErr := engine.ReadNodeRange(dlCtx, item.node, s.blobFetcher, masterKey, off, cl)
			if rErr != nil || len(chunk) == 0 {
				if rErr != nil {
					return rErr
				}
				return errors.New("empty response from Telegram")
			}
			wErr := writeFn(chunk)
			n := int64(len(chunk))
			clear(chunk)
			if wErr != nil {
				return wErr
			}
			off += n
			rem -= n
			bytesDone += n
			if now := time.Now(); now.Sub(lastEmit) >= 250*time.Millisecond {
				emit(displayName, idx, "running", "")
				lastEmit = now
			}
		}
		return nil
	}

	if body.Mode == "zip" {
		target := uniqueDownloadPath(dlDir, label+".zip")
		tmpPath := target + ".part"
		f, oErr := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if oErr != nil {
			writeError(w, http.StatusInternalServerError, "DOWNLOAD_WRITE_FAILED", oErr.Error())
			return
		}
		zw := zip.NewWriter(f)
		emit(filepath.Base(target), 0, "running", "")
		for i, item := range items {
			hdr := &zip.FileHeader{Name: filepath.ToSlash(item.relPath), Method: zipMethodForCategory(item.node.Category), Modified: time.Now()}
			fw, cErr := zw.CreateHeader(hdr)
			if cErr != nil {
				_ = zw.Close(); _ = f.Close(); _ = os.Remove(tmpPath)
				emit(filepath.Base(target), i, "failed", cErr.Error())
				writeError(w, http.StatusInternalServerError, "ZIP_CREATE_FAILED", cErr.Error())
				return
			}
			if sErr := streamNodeTo(item, i, filepath.Base(target), func(b []byte) error { _, we := fw.Write(b); return we }); sErr != nil {
				_ = zw.Close(); _ = f.Close(); _ = os.Remove(tmpPath)
				if errors.Is(sErr, context.Canceled) || dlCtx.Err() == context.Canceled {
					emit(filepath.Base(target), i, "cancelled", "")
					runtime.GC()
					writeJSON(w, http.StatusOK, map[string]any{"job_id": jobID, "cancelled": true})
					return
				}
				emit(filepath.Base(target), i, "failed", sErr.Error())
				writeError(w, http.StatusBadGateway, "DOWNLOAD_FETCH_FAILED", sErr.Error())
				return
			}
		}
		if err := zw.Close(); err != nil {
			_ = f.Close(); _ = os.Remove(tmpPath)
			writeError(w, http.StatusInternalServerError, "ZIP_CLOSE_FAILED", err.Error())
			return
		}
		_ = f.Close()
		if err := os.Rename(tmpPath, target); err != nil {
			_ = os.Remove(tmpPath)
			writeError(w, http.StatusInternalServerError, "DOWNLOAD_RENAME_FAILED", err.Error())
			return
		}
		emit(filepath.Base(target), len(items), "completed", "")
		writeJSON(w, http.StatusOK, map[string]any{"job_id": jobID, "saved_path": target, "name": filepath.Base(target), "files": len(items), "bytes": bytesDone})
		return
	}

	destRoot := uniqueDownloadPath(dlDir, label)
	emit(filepath.Base(destRoot), 0, "running", "")
	for i, item := range items {
		fullDest := filepath.Join(destRoot, item.relPath)
		if mkErr := os.MkdirAll(filepath.Dir(fullDest), 0o755); mkErr != nil {
			emit(filepath.Base(destRoot), i, "failed", mkErr.Error())
			writeError(w, http.StatusInternalServerError, "DOWNLOAD_DIR_FAILED", mkErr.Error())
			return
		}
		tmp := fullDest + ".part"
		f, oErr := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if oErr != nil {
			emit(filepath.Base(destRoot), i, "failed", oErr.Error())
			writeError(w, http.StatusInternalServerError, "DOWNLOAD_WRITE_FAILED", oErr.Error())
			return
		}
		sErr := streamNodeTo(item, i, filepath.Base(destRoot), func(b []byte) error { _, we := f.Write(b); return we })
		_ = f.Close()
		if sErr != nil {
			_ = os.Remove(tmp)
			if errors.Is(sErr, context.Canceled) || dlCtx.Err() == context.Canceled {
				emit(filepath.Base(destRoot), i, "cancelled", "")
				runtime.GC()
				writeJSON(w, http.StatusOK, map[string]any{"job_id": jobID, "cancelled": true})
				return
			}
			emit(filepath.Base(destRoot), i, "failed", sErr.Error())
			writeError(w, http.StatusBadGateway, "DOWNLOAD_FETCH_FAILED", sErr.Error())
			return
		}
		if rErr := os.Rename(tmp, fullDest); rErr != nil {
			_ = os.Remove(tmp)
			writeError(w, http.StatusInternalServerError, "DOWNLOAD_RENAME_FAILED", rErr.Error())
			return
		}
	}
	emit(filepath.Base(destRoot), len(items), "completed", "")
	writeJSON(w, http.StatusOK, map[string]any{"job_id": jobID, "saved_path": destRoot, "name": filepath.Base(destRoot), "files": len(items), "bytes": bytesDone})
}
