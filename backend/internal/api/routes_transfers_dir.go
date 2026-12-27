package api

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
	"github.com/zeebo/blake3"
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
	info, err := os.Stat(dirPath)
	if dirPath == "" || err != nil || !info.IsDir() {
		writeError(w, http.StatusBadRequest, "DIR_NOT_FOUND", "Directory does not exist")
		return
	}
	var count int
	var totalBytes int64
	_ = filepath.WalkDir(dirPath, func(_ string, d fs.DirEntry, wErr error) error {
		if wErr != nil || d.IsDir() {
			return nil
		}
		if fi, sErr := d.Info(); sErr == nil && !fi.IsDir() {
			count++
			totalBytes += fi.Size()
		}
		return nil
	})
	name := strings.TrimSpace(filepath.Base(filepath.Clean(dirPath)))
	if name == "" || name == "." || name == string(filepath.Separator) {
		name = "Uploaded Folder"
	}
	writeJSON(w, http.StatusOK, map[string]any{"name": name, "file_count": count, "total_bytes": totalBytes})
}

func (s *Server) handleUploadLocalDir(w http.ResponseWriter, r *http.Request) {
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
	info, err := os.Stat(dirPath)
	if err != nil || !info.IsDir() {
		writeError(w, http.StatusBadRequest, "DIR_NOT_FOUND", "Directory does not exist")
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
		mk, mkErr := s.vaultKeyFn()
		if mkErr != nil {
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
			if d.IsDir() {
				allDirs = append(allDirs, p)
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
		zipNodeID := s.startLocalDirZipUpload(drive, parentID, dirPath, folderName, db, vaultMK, zipFiles, emptyDirs)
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

	folderIDs := map[string]string{dirPath: rootID}
	var filePaths []string
	if walkErr := filepath.WalkDir(dirPath, func(p string, d fs.DirEntry, wErr error) error {
		if wErr != nil || p == dirPath {
			return nil
		}
		if d.IsDir() {
			pID := folderIDs[filepath.Dir(p)]
			if pID == "" {
				pID = rootID
			}
			fNode, cErr := vfs.CreateFolder(r.Context(), db, uuid.NewString(), pID, d.Name())
			if cErr != nil {
				log.Printf("aerodrive: uploadLocalDir create folder %s: %v", p, cErr)
				return nil
			}
			if fNode.ID != "" {
				folderIDs[p] = fNode.ID
			}
			return nil
		}
		filePaths = append(filePaths, p)
		return nil
	}); walkErr != nil {
		log.Printf("aerodrive: uploadLocalDir walk %s: %v", dirPath, walkErr)
	}

	go func() {
		defer clear(vaultMK)
		batchCtx, batchCancel := context.WithCancel(s.baseCtx)
		defer batchCancel()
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
		for _, fp := range filePaths {
			select {
			case <-batchCtx.Done():
				return
			default:
			}
			fi, statErr := os.Stat(fp)
			if statErr != nil || fi.IsDir() {
				continue
			}
			name := filepath.Base(fp)
			mime := inferMimeType(name)
			cat := inferCategory(name)
			jobID := uuid.NewString()
			pID := folderIDs[filepath.Dir(fp)]
			if pID == "" {
				pID = rootID
			}

			// Finding #6: Pre-hash normal-drive files so identical content reuses the existing blob
			// (incrementing ref_count) instead of failing the idx_blobs_dedup unique index.
			if drive != "vault" {
				if hf, hOpenErr := os.Open(fp); hOpenErr == nil {
					preH := blake3.New()
					_, hCopyErr := io.Copy(preH, hf)
					_ = hf.Close()
					if hCopyErr == nil {
						preHex := hex.EncodeToString(preH.Sum(nil))
						var existingBlobID string
						if db.QueryRowContext(batchCtx, `SELECT id FROM blobs WHERE kind = 'individual' AND blake3_hash = ? LIMIT 1`, preHex).Scan(&existingBlobID) == nil && existingBlobID != "" {
							nodeID := uuid.NewString()
							ts := time.Now().Unix()
							tx, txErr := db.BeginTx(batchCtx, nil)
							if txErr == nil {
								_, rErr := tx.ExecContext(batchCtx, `UPDATE blobs SET ref_count = ref_count + 1 WHERE id = ?`, existingBlobID)
								_, nErr := tx.ExecContext(batchCtx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at)
VALUES (?, ?, ?, 'file', ?, ?, ?, ?, 0, ?, ?)`,
									nodeID, pID, name, mime, cat, fi.Size(), existingBlobID, ts, ts)
								if rErr == nil && nErr == nil && tx.Commit() == nil {
									uploadedAny = true
									dedupedCount++
									s.hub.Broadcast("transfer.progress", map[string]any{
										"job_id": jobID, "name": name, "drive": drive,
										"direction": "upload", "bytes_done": fi.Size(), "bytes_total": fi.Size(),
										"parts_done": 1, "parts_total": 1, "phase": "deduped", "status": "deduped", "deduped": true,
									})
									continue
								}
								_ = tx.Rollback()
							}
						}
					}
				}
			}

			if s.uploadSingleDirFile(batchCtx, dirFileUploadParams{
				drive: drive, db: db, fp: fp, fi: fi, pID: pID, name: name,
				mime: mime, cat: cat, jobID: jobID, vaultMK: vaultMK, reportFail: reportFail,
			}) {
				uploadedAny = true
				uploadedCount++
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
				s.persistVaultIfUnlocked(batchCtx)
			}
			s.markDriveDirty(drive)
			s.hub.Broadcast("drive.refresh", map[string]any{"drive": drive})
		}
	}()

	writeJSON(w, http.StatusAccepted, map[string]any{
		"ok":             true,
		"root_folder_id": rootID,
		"queued_files":   len(filePaths),
	})
}
