package api

import (
	"context"
	"encoding/json"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"github.com/krrish1411/aerodrive/backend/internal/pcsync"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func inspectLocalDirStats(dirPath string) (count int, totalBytes int64) {
	_ = filepath.WalkDir(dirPath, func(p string, d fs.DirEntry, wErr error) error {
		if wErr != nil || pcsync.ShouldIgnorePath(p) {
			if wErr == nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() || d.Type()&fs.ModeSymlink != 0 || !d.Type().IsRegular() {
			return nil
		}
		if fi, sErr := d.Info(); sErr == nil && fi.Mode().IsRegular() {
			count++
			totalBytes += fi.Size()
		}
		return nil
	})
	return count, totalBytes
}

func (s *Server) handleInspectLocalPaths(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Paths []string `json:"paths"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid JSON body")
		return
	}
	type inspectedDir struct {
		Path       string `json:"path"`
		Name       string `json:"name"`
		FileCount  int    `json:"file_count"`
		TotalBytes int64  `json:"total_bytes"`
	}
	var hasDirs bool
	var firstDirPath, firstDirName string
	var fileCount int
	var totalBytes int64
	var dirs []inspectedDir
	var looseFiles []string
	for _, raw := range req.Paths {
		p := strings.TrimSpace(raw)
		if p == "" {
			continue
		}
		fi, err := os.Lstat(p)
		if err != nil || fi.Mode()&os.ModeSymlink != 0 || isPathInsideDataDir(s.paths.DataDir, p) {
			continue
		}
		if fi.IsDir() {
			if !hasDirs {
				hasDirs = true
				firstDirPath = p
				firstDirName = filepath.Base(p)
			}
			var dCount int
			var dBytes int64
			_ = filepath.WalkDir(p, func(wp string, d os.DirEntry, wErr error) error {
				if wErr != nil || pcsync.ShouldIgnorePath(wp) {
					if wErr == nil && d.IsDir() {
						return filepath.SkipDir
					}
					return nil
				}
				if d.IsDir() || d.Type()&fs.ModeSymlink != 0 || !d.Type().IsRegular() {
					return nil
				}
				if info, iErr := d.Info(); iErr == nil && info.Mode().IsRegular() {
					fileCount++
					totalBytes += info.Size()
					dCount++
					dBytes += info.Size()
				}
				return nil
			})
			dirs = append(dirs, inspectedDir{Path: p, Name: filepath.Base(p), FileCount: dCount, TotalBytes: dBytes})
			continue
		}
		fileCount++
		totalBytes += fi.Size()
		looseFiles = append(looseFiles, p)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"has_dirs":       hasDirs,
		"first_dir_path": firstDirPath,
		"first_dir_name": firstDirName,
		"file_count":     fileCount,
		"total_bytes":    totalBytes,
		"dirs":           dirs,
		"loose_files":    looseFiles,
	})
}

type uploadLocalPathsReq struct {
	Drive    string   `json:"drive"`
	ParentID string   `json:"parent_id"`
	Paths    []string `json:"paths"`
}

// handleUploadLocalPaths uploads OS-dropped files/directories directly from disk
// with BLAKE3 dedup on Normal Drive and throttled transfer.progress WS events.
func (s *Server) handleUploadLocalPaths(w http.ResponseWriter, r *http.Request) {
	if s.IsOffline() {
		writeError(w, http.StatusServiceUnavailable, "OFFLINE_READ_ONLY", "Offline mode is enabled.")
		return
	}
	var req uploadLocalPathsReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid JSON body")
		return
	}
	if len(req.Paths) == 0 {
		writeError(w, http.StatusBadRequest, "PATHS_REQUIRED", "paths array is required")
		return
	}
	drive := req.Drive
	if drive != "vault" {
		drive = "normal"
	}
	var vaultMK []byte
	if drive == "vault" {
		if s.vaultKeyFn == nil {
			writeError(w, http.StatusLocked, "ERR_VAULT_LOCKED", "Vault is locked.")
			return
		}
		mk, err := s.vaultKeyFn()
		if err != nil {
			writeError(w, http.StatusLocked, "ERR_VAULT_LOCKED", "Vault is locked.")
			return
		}
		vaultMK = mk
	}
	parentID := req.ParentID
	if parentID == "" {
		if drive == "vault" {
			parentID = vfs.VaultRootID
		} else {
			parentID = vfs.NormalRootID
		}
	}
	db, ok := s.resolveDriveDB(w, drive)
	if !ok {
		clear(vaultMK)
		return
	}
	if s.commitVol == nil {
		clear(vaultMK)
		writeError(w, http.StatusServiceUnavailable, "STORAGE_NOT_CONFIGURED", "Telegram storage channel not configured")
		return
	}

	var files []string
	for _, raw := range req.Paths {
		p := strings.TrimSpace(raw)
		if p == "" {
			continue
		}
		fi, err := os.Lstat(p)
		if err != nil || fi.Mode()&os.ModeSymlink != 0 || isPathInsideDataDir(s.paths.DataDir, p) {
			continue
		}
		if fi.IsDir() {
			_ = filepath.WalkDir(p, func(wp string, d os.DirEntry, wErr error) error {
				if wErr != nil || pcsync.ShouldIgnorePath(wp) {
					if wErr == nil && d.IsDir() {
						return filepath.SkipDir
					}
					return nil
				}
				if !d.IsDir() && d.Type()&fs.ModeSymlink == 0 && d.Type().IsRegular() {
					files = append(files, wp)
				}
				return nil
			})
			continue
		}
		if !fi.Mode().IsRegular() {
			continue
		}
		files = append(files, p)
	}
	if len(files) == 0 {
		clear(vaultMK)
		writeError(w, http.StatusBadRequest, "NO_VALID_FILES", "No readable files found in dropped paths")
		return
	}

	batchJobID := "batch-" + uuid.NewString()
	go func() {
		defer clear(vaultMK)
		batchCtx, batchCancel := context.WithCancel(s.baseCtx)
		s.registerDriveTransferCancel(batchJobID, drive, batchCancel)
		defer func() {
			batchCancel()
			s.unregisterTransferCancel(batchJobID)
		}()
		uploadedAny := false
		reportFail := func(jobID, name string, size int64, reason string) {
			s.hub.Broadcast("transfer.progress", map[string]any{
				"job_id": jobID, "name": name, "drive": drive,
				"direction": "upload", "bytes_done": 0, "bytes_total": size,
				"phase": "failed", "status": "failed", "error_msg": reason,
			})
		}
		queuedItems := s.buildAndBroadcastQueuedItems(drive, files, func(_ string) string { return parentID })
		startVaultEpoch := s.VaultEpoch()
		for _, item := range queuedItems {
			if batchCtx.Err() != nil {
				return
			}
			if up, _ := s.uploadSingleDirFile(batchCtx, dirFileUploadParams{
				drive: drive, db: db, fp: item.fp, fi: item.fi, pID: item.pID,
				name: item.name, mime: inferMimeType(item.name), cat: inferCategory(item.name),
				jobID: item.jobID, vaultMK: vaultMK, startVaultEpoch: startVaultEpoch, reportFail: reportFail,
			}); up {
				uploadedAny = true
			}
		}
		if uploadedAny {
			if drive == "vault" {
				if pErr := s.persistVaultIfUnlocked(batchCtx); pErr != nil {
					log.Printf("aerodrive: uploadLocalPaths vault persist failed: %v", pErr)
					reportFail(batchJobID, "Vault batch", 0, "VAULT_PERSIST_FAILED: "+pErr.Error())
				}
			}
			s.markDriveDirty(drive)
			s.hub.Broadcast("drive.refresh", map[string]any{"drive": drive})
		}
	}()

	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "batch_job_id": batchJobID, "queued_files": len(files)})
}
