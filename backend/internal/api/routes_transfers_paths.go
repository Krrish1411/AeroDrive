package api

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"github.com/krrish1411/aerodrive/backend/internal/pcsync"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func (s *Server) handleInspectLocalPaths(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Paths []string `json:"paths"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid JSON body")
		return
	}
	var hasDirs bool
	var firstDirPath, firstDirName string
	var fileCount int
	var totalBytes int64
	for _, raw := range req.Paths {
		p := strings.TrimSpace(raw)
		if p == "" {
			continue
		}
		fi, err := os.Stat(p)
		if err != nil {
			continue
		}
		if fi.IsDir() {
			if !hasDirs {
				hasDirs = true
				firstDirPath = p
				firstDirName = filepath.Base(p)
			}
			_ = filepath.WalkDir(p, func(wp string, d os.DirEntry, wErr error) error {
				if wErr != nil || pcsync.ShouldIgnorePath(wp) {
					if wErr == nil && d.IsDir() {
						return filepath.SkipDir
					}
					return nil
				}
				if d.IsDir() {
					return nil
				}
				if info, iErr := d.Info(); iErr == nil {
					fileCount++
					totalBytes += info.Size()
				}
				return nil
			})
			continue
		}
		fileCount++
		totalBytes += fi.Size()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"has_dirs":       hasDirs,
		"first_dir_path": firstDirPath,
		"first_dir_name": firstDirName,
		"file_count":     fileCount,
		"total_bytes":    totalBytes,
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
		fi, err := os.Stat(p)
		if err != nil {
			continue
		}
		if fi.IsDir() {
			_ = filepath.WalkDir(p, func(wp string, d os.DirEntry, wErr error) error {
				if wErr == nil && !d.IsDir() {
					files = append(files, wp)
				}
				return nil
			})
			continue
		}
		files = append(files, p)
	}
	if len(files) == 0 {
		clear(vaultMK)
		writeError(w, http.StatusBadRequest, "NO_VALID_FILES", "No readable files found in dropped paths")
		return
	}

	go func() {
		defer clear(vaultMK)
		batchCtx, batchCancel := context.WithCancel(s.baseCtx)
		defer batchCancel()
		uploadedAny := false
		reportFail := func(jobID, name string, size int64, reason string) {
			s.hub.Broadcast("transfer.progress", map[string]any{
				"job_id": jobID, "name": name, "drive": drive,
				"direction": "upload", "bytes_done": 0, "bytes_total": size,
				"phase": "failed", "status": "failed", "error_msg": reason,
			})
		}
		for _, fp := range files {
			if batchCtx.Err() != nil {
				return
			}
			fi, err := os.Stat(fp)
			if err != nil || fi.IsDir() {
				continue
			}
			name := filepath.Base(fp)
			if s.uploadSingleDirFile(batchCtx, dirFileUploadParams{
				drive: drive, db: db, fp: fp, fi: fi, pID: parentID,
				name: name, mime: inferMimeType(name), cat: inferCategory(name),
				jobID: uuid.NewString(), vaultMK: vaultMK, reportFail: reportFail,
			}) {
				uploadedAny = true
			}
		}
		if uploadedAny {
			if drive == "vault" {
				s.persistVaultIfUnlocked(batchCtx)
			}
			s.markDriveDirty(drive)
			s.hub.Broadcast("drive.refresh", map[string]any{"drive": drive})
		}
	}()

	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "queued_files": len(files)})
}
