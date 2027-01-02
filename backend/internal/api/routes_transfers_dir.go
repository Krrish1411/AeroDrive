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
	"github.com/krrish1411/aerodrive/backend/internal/tg"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

type uploadLocalDirReq struct {
	Drive    string `json:"drive"`
	ParentID string `json:"parent_id"`
	DirPath  string `json:"dir_path"`
	Mode     string `json:"mode"`
}

func (s *Server) handleInspectLocalDir(w http.ResponseWriter, r *http.Request) {
	var req struct {
		DirPath string `json:"dir_path"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid JSON body")
		return
	}
	dirPath := strings.TrimSpace(req.DirPath)
	info, err := os.Lstat(dirPath)
	if dirPath == "" || err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() || isPathInsideDataDir(s.paths.DataDir, dirPath) {
		writeError(w, http.StatusBadRequest, "DIR_NOT_FOUND", "Directory does not exist or is forbidden")
		return
	}
	count, totalBytes := inspectLocalDirStats(dirPath)
	name := strings.TrimSpace(filepath.Base(filepath.Clean(dirPath)))
	if name == "" || name == "." || name == string(filepath.Separator) {
		name = "Uploaded Folder"
	}
	writeJSON(w, http.StatusOK, map[string]any{"name": name, "file_count": count, "total_bytes": totalBytes})
}

func (s *Server) handleUploadLocalDir(w http.ResponseWriter, r *http.Request) {
	if s.IsOffline() {
		writeError(w, http.StatusServiceUnavailable, "OFFLINE_READ_ONLY", "Offline mode is enabled. Changes are disabled while offline.")
		return
	}
	var req uploadLocalDirReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid JSON body")
		return
	}
	dirPath := strings.TrimSpace(req.DirPath)
	if dirPath == "" {
		writeError(w, http.StatusBadRequest, "DIR_PATH_REQUIRED", "dir_path is required")
		return
	}
	info, err := os.Lstat(dirPath)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() || isPathInsideDataDir(s.paths.DataDir, dirPath) {
		writeError(w, http.StatusBadRequest, "DIR_NOT_FOUND", "Directory does not exist or is forbidden")
		return
	}
	drive := req.Drive
	if drive != "vault" {
		drive = "normal"
	}
	var vaultMK []byte
	var startVaultEpoch uint64
	if drive == "vault" {
		if s.vaultKeyFn == nil {
			writeError(w, http.StatusLocked, "ERR_VAULT_LOCKED", "Vault is locked.")
			return
		}
		mk, mkErr := s.vaultKeyFn()
		if mkErr != nil {
			writeError(w, http.StatusLocked, "ERR_VAULT_LOCKED", "Vault is locked.")
			return
		}
		vaultMK = mk
		startVaultEpoch = s.VaultEpoch()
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

	folderName := strings.TrimSpace(filepath.Base(filepath.Clean(dirPath)))
	if folderName == "" || folderName == "." || folderName == string(filepath.Separator) {
		folderName = "Uploaded Folder"
	}
	if req.Mode == "zip_folder" {
		var zipFiles []string
		var allDirs []string
		hasFileDir := map[string]bool{}
		_ = filepath.WalkDir(dirPath, func(p string, d fs.DirEntry, wErr error) error {
			if wErr != nil || p == dirPath {
				return nil
			}
			if pcsync.ShouldIgnorePath(p) {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				allDirs = append(allDirs, p)
				return nil
			}
			if d.Type()&fs.ModeSymlink != 0 || !d.Type().IsRegular() {
				return nil
			}
			zipFiles = append(zipFiles, p)
			for cur := filepath.Dir(p); cur != dirPath && strings.HasPrefix(cur, dirPath); cur = filepath.Dir(cur) {
				hasFileDir[cur] = true
			}
			return nil
		})
		var emptyDirs []string
		for _, dp := range allDirs {
			if !hasFileDir[dp] {
				if rel, rErr := filepath.Rel(dirPath, dp); rErr == nil && !strings.HasPrefix(rel, "..") {
					emptyDirs = append(emptyDirs, filepath.ToSlash(rel))
				}
			}
		}
		if len(zipFiles) == 0 && len(emptyDirs) == 0 {
			clear(vaultMK)
			writeError(w, http.StatusBadRequest, "EMPTY_DIRECTORY", "Selected folder contains no files or subfolders to zip.")
			return
		}
		zipNodeID := s.startLocalDirZipUpload(drive, parentID, dirPath, folderName, db, vaultMK, startVaultEpoch, zipFiles, emptyDirs)
		writeJSON(w, http.StatusAccepted, map[string]any{
			"ok":             true,
			"root_folder_id": zipNodeID,
			"queued_files":   len(zipFiles),
			"mode":           "zip_folder",
		})
		return
	}
	rootNode, err := vfs.CreateFolder(r.Context(), db, uuid.NewString(), parentID, folderName)
	if err != nil {
		clear(vaultMK)
		writeError(w, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}
	rootID := rootNode.ID
	treeFolders := []tg.OpsFolderNode{{ID: rootNode.ID, ParentID: parentID, Name: rootNode.Name}}

	folderIDs := map[string]string{dirPath: rootID}
	failedDirs := map[string]bool{}
	var filePaths []string
	if walkErr := filepath.WalkDir(dirPath, func(p string, d fs.DirEntry, wErr error) error {
		if wErr != nil || p == dirPath { return nil }
		if pcsync.ShouldIgnorePath(p) {
			if d.IsDir() { return filepath.SkipDir }
			return nil
		}
		if d.IsDir() {
			if hasFailedDirPrefix(failedDirs, p) { failedDirs[p] = true; return filepath.SkipDir }
			pID := folderIDs[filepath.Dir(p)]
			if pID == "" { failedDirs[p] = true; return filepath.SkipDir }
			fNode, cErr := vfs.CreateFolder(r.Context(), db, uuid.NewString(), pID, d.Name())
			if cErr != nil {
				lp := p
				if drive == "vault" { lp = "<vault-item>" }
				log.Printf("aerodrive: uploadLocalDir create folder %s: %v", lp, cErr)
				failedDirs[p] = true
				return filepath.SkipDir
			}
			if fNode.ID != "" {
				folderIDs[p] = fNode.ID
				treeFolders = append(treeFolders, tg.OpsFolderNode{ID: fNode.ID, ParentID: pID, Name: fNode.Name})
			}
			return nil
		}
		if hasFailedDirPrefix(failedDirs, p) || d.Type()&fs.ModeSymlink != 0 || !d.Type().IsRegular() { return nil }
		filePaths = append(filePaths, p)
		return nil
	}); walkErr != nil {
		ld := dirPath
		if drive == "vault" {
			ld = "<vault-item>"
		}
		log.Printf("aerodrive: uploadLocalDir walk %s: %v", ld, walkErr)
	}
	s.emitMkdirTreeAsync(drive, treeFolders)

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
		uploadedCount := 0
		dedupedCount := 0
		var failedFiles []string
		reportFail := func(jobID, name string, size int64, reason string) {
			failedFiles = append(failedFiles, name)
			s.hub.Broadcast("transfer.progress", map[string]any{
				"job_id": jobID, "name": name, "drive": drive,
				"direction": "upload", "bytes_done": 0, "bytes_total": size,
				"phase": "failed", "status": "failed", "error_msg": reason,
			})
		}
		queuedItems := s.buildAndBroadcastQueuedItems(drive, filePaths, func(fp string) string {
			pID := folderIDs[filepath.Dir(fp)]
			if pID == "" {
				return rootID
			}
			return pID
		})
		for idx, item := range queuedItems {
			vaultStale := drive == "vault" && (s.vaultHolder == nil || !s.vaultHolder.IsUnlocked() || s.VaultEpoch() != startVaultEpoch)
			if vaultStale || batchCtx.Err() != nil {
				for _, rem := range queuedItems[idx:] {
					s.hub.Broadcast("transfer.progress", map[string]any{"job_id": rem.jobID, "name": rem.name, "drive": drive, "direction": "upload", "bytes_done": 0, "bytes_total": rem.fi.Size(), "phase": "cancelled", "status": "cancelled"})
				}
				return
			}
			fp, fi, name, jobID, pID := item.fp, item.fi, item.name, item.jobID, item.pID
			mime := inferMimeType(name)
			cat := inferCategory(name)

			if up, deduped := s.uploadSingleDirFile(batchCtx, dirFileUploadParams{
				drive: drive, db: db, fp: fp, fi: fi, pID: pID, name: name,
				mime: mime, cat: cat, jobID: jobID, vaultMK: vaultMK,
				startVaultEpoch: startVaultEpoch, reportFail: reportFail,
			}); up {
				uploadedAny = true
				if deduped {
					dedupedCount++
				} else {
					uploadedCount++
				}
			}
		}
		if len(failedFiles) > 0 || uploadedCount > 0 || dedupedCount > 0 {
			s.hub.Broadcast("transfer.dir_summary", map[string]any{
				"drive":          drive,
				"uploaded_count": uploadedCount,
				"deduped_count":  dedupedCount,
				"failed_count":   len(failedFiles),
				"failed_files":   failedFiles,
			})
		}
		if uploadedAny {
			if drive == "vault" {
				if pErr := s.persistVaultIfUnlocked(batchCtx); pErr != nil {
					log.Printf("aerodrive: uploadLocalDir vault persist failed: %v", pErr)
					reportFail(batchJobID, folderName, 0, "VAULT_PERSIST_FAILED: "+pErr.Error())
				}
			}
			s.markDriveDirty(drive)
			s.hub.Broadcast("drive.refresh", map[string]any{"drive": drive})
		}
	}()

	writeJSON(w, http.StatusAccepted, map[string]any{
		"ok":             true,
		"batch_job_id":   batchJobID,
		"root_folder_id": rootID,
		"queued_files":   len(filePaths),
	})
}
