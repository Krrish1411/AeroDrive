package api

import (
	"archive/zip"
	"context"
	"errors"
	"net/http"
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/engine"
)

// handleDownloadBatchZip streams requested files/folders directly as application/zip
// over HTTP (zero local disk write), enabling Android MediaStore downloads with zero permission errors.
func (s *Server) handleDownloadBatchZip(w http.ResponseWriter, r *http.Request) {
	if s.blobFetcher == nil {
		writeError(w, http.StatusServiceUnavailable, "DOWNLOAD_NOT_CONFIGURED", "Blob fetcher is not configured.")
		return
	}
	s.ramPurger.Touch()
	defer s.ramPurger.PurgeNow(false)
	q := r.URL.Query()
	drive := q.Get("drive")
	if drive == "" {
		drive = "normal"
	}
	s.touchVaultActivity(drive)
	rawIDs := strings.TrimSpace(q.Get("ids"))
	if rawIDs == "" {
		writeError(w, http.StatusBadRequest, "MISSING_NODES", "ids query parameter is required.")
		return
	}
	nodeIDs := make([]string, 0)
	for _, part := range strings.Split(rawIDs, ",") {
		if id := strings.TrimSpace(part); id != "" {
			nodeIDs = append(nodeIDs, id)
		}
	}
	if len(nodeIDs) == 0 {
		writeError(w, http.StatusBadRequest, "MISSING_NODES", "No valid node IDs supplied.")
		return
	}

	var masterKey []byte
	if drive == "vault" {
		if s.vaultKeyFn == nil {
			writeError(w, http.StatusLocked, "ERR_VAULT_LOCKED", "Vault is locked.")
			return
		}
		var kErr error
		masterKey, kErr = s.vaultKeyFn()
		if kErr != nil {
			writeError(w, http.StatusLocked, "ERR_VAULT_LOCKED", "Vault is locked.")
			return
		}
		defer clear(masterKey)
	}

	db, ok := s.resolveDriveDB(w, drive)
	if !ok {
		return
	}
	jobID := strings.TrimSpace(q.Get("job_id"))
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	if jobID != "" {
		s.registerDriveTransferCancel(jobID, drive, cancel)
		defer s.unregisterTransferCancel(jobID)
	}

	items, totalBytes, firstLabel, err := expandDownloadNodes(ctx, db, nodeIDs)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DOWNLOAD_EXPAND_FAILED", err.Error())
		return
	}
	if len(items) == 0 {
		writeError(w, http.StatusBadRequest, "EMPTY_FOLDER", "Selected folder(s) contain no files.")
		return
	}

	zipName := strings.TrimSpace(q.Get("name"))
	if zipName == "" {
		zipName = firstLabel
	}
	if zipName == "" {
		zipName = "AeroDrive_Download"
	}
	if !strings.HasSuffix(strings.ToLower(zipName), ".zip") {
		zipName += ".zip"
	}
	safeName := filepath.Base(zipName)

	asciiName := strings.NewReplacer("\r", "", "\n", "", `"`, "").Replace(safeName)
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Accept-Ranges", "none")
	w.Header().Set("Content-Disposition", `attachment; filename="`+asciiName+`"; filename*=UTF-8''`+url.PathEscape(asciiName))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if drive == "vault" {
		w.Header().Set("Cache-Control", "no-store, private")
		w.Header().Set("Pragma", "no-cache")
	}

	zw := zip.NewWriter(w)
	var doneBytes int64
	startedAt := time.Now()
	lastEmit := time.Time{}
	emitProgress := func(partsDone int, phase, status string, errMsg ...string) {
		if jobID == "" {
			return
		}
		var speed int64
		if elapsed := time.Since(startedAt).Seconds(); elapsed > 0.05 && status == "running" {
			speed = int64(float64(doneBytes) / elapsed)
		}
		p := map[string]any{
			"job_id": jobID, "name": safeName, "drive": drive,
			"direction": "download", "bytes_done": doneBytes, "bytes_total": totalBytes,
			"speed_bps": speed, "parts_done": partsDone, "parts_total": len(items),
			"phase": phase, "status": status,
		}
		if len(errMsg) > 0 && errMsg[0] != "" {
			p["error"] = errMsg[0]
		}
		s.hub.Broadcast("transfer.progress", p)
	}
	emitProgress(0, "zipping_download", "running")
	hadErr := false
	for idx, item := range items {
		if ctx.Err() != nil {
			emitProgress(idx, "cancelled", "cancelled")
			runtime.GC()
			return
		}
		hdr := &zip.FileHeader{
			Name:     filepath.ToSlash(item.relPath),
			Method:   zipMethodForCategory(item.node.Category),
			Modified: time.Now(),
		}
		fw, cErr := zw.CreateHeader(hdr)
		if cErr != nil {
			emitProgress(idx, "failed", "failed")
			hadErr = true
			break
		}
		var off int64
		rem := item.node.SizeBytes
		for rem > 0 {
			if err := s.pauseGate.WaitIfPaused(ctx, jobID, func(paused bool) {
				if paused {
					emitProgress(idx, "paused", "paused")
				} else {
					emitProgress(idx, "zipping_download", "running")
				}
			}); err != nil {
				emitProgress(idx, "cancelled", "cancelled")
				runtime.GC()
				return
			}
			cl := min(int64(engine.ChunkSize), rem)
			var chunk []byte
			var rErr error
			for attempt := 0; attempt < 3; attempt++ {
				chunk, rErr = engine.ReadNodeRangeDB(ctx, db, item.node, s.blobFetcher, masterKey, off, cl)
				if rErr == nil && len(chunk) > 0 {
					break
				}
				if errors.Is(rErr, context.Canceled) || ctx.Err() != nil {
					break
				}
				if attempt < 2 {
					select {
					case <-ctx.Done():
						rErr = ctx.Err()
					case <-time.After(300 * time.Millisecond):
					}
					if ctx.Err() != nil {
						break
					}
				}
			}
			if rErr != nil || len(chunk) == 0 {
				if errors.Is(rErr, context.Canceled) || ctx.Err() != nil {
					emitProgress(idx, "cancelled", "cancelled")
					runtime.GC()
					return
				}
				if rErr == nil {
					rErr = errors.New("empty chunk")
				}
				emitProgress(idx, "failed", "failed", rErr.Error())
				hadErr = true
				break
			}
			_, wErr := fw.Write(chunk)
			n := int64(len(chunk))
			clear(chunk)
			if wErr != nil {
				if ctx.Err() != nil {
					emitProgress(idx, "cancelled", "cancelled")
					runtime.GC()
					return
				}
				emitProgress(idx, "failed", "failed")
				hadErr = true
				break
			}
			off += n
			rem -= n
			doneBytes += n
			if time.Since(lastEmit) >= 250*time.Millisecond {
				s.touchVaultActivity(drive)
				emitProgress(idx, "zipping_download", "running")
				lastEmit = time.Now()
			}
		}
		if hadErr {
			break
		}
	}
	if hadErr {
		return
	}
	if cErr := zw.Close(); cErr != nil {
		emitProgress(len(items), "failed", "failed")
		return
	}
	emitProgress(len(items), "completed", "completed")
}
