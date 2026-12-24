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
	"runtime"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/tg"
	"github.com/krrish1411/aerodrive/backend/internal/thumbs"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
	"github.com/zeebo/blake3"
)

type uploadLocalDirReq struct {
	Drive    string `json:"drive"`
	ParentID string `json:"parent_id"`
	DirPath  string `json:"dir_path"`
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
		ctx, cancel := context.WithTimeout(s.baseCtx, 30*time.Minute)
		defer cancel()
		uploadedAny := false
		for _, fp := range filePaths {
			select {
			case <-ctx.Done():
				return
			default:
			}
			fi, statErr := os.Stat(fp)
			if statErr != nil || fi.IsDir() {
				continue
			}
			f, openErr := os.Open(fp)
			if openErr != nil {
				log.Printf("aerodrive: uploadLocalDir open %s: %v", fp, openErr)
				continue
			}
			name := filepath.Base(fp)
			mime := inferMimeType(name)
			cat := inferCategory(name)
			jobID := uuid.NewString()
			h := blake3.New()
			counter := &countingReader{
				r: io.TeeReader(f, h),
				onTick: func(done int64, speedBps int64) {
					var ms runtime.MemStats
					runtime.ReadMemStats(&ms)
					s.hub.Broadcast("transfer.progress", map[string]any{
						"job_id": jobID, "name": name, "drive": drive,
						"direction": "upload", "bytes_done": done, "bytes_total": fi.Size(),
						"speed_bps": speedBps, "ram_used_bytes": ms.HeapAlloc,
						"parts_done": 0, "parts_total": 1, "phase": "uploading", "status": "running",
					})
				},
			}
			var uploadSrc io.Reader = counter
			blobKind := "individual"
			isEnc := 0
			if drive == "vault" {
				blobKind = "vault_volume"
				isEnc = 1
				encReader, encErr := crypto.NewADVCEncryptReader(counter, vaultMK)
				if encErr != nil {
					_ = f.Close()
					log.Printf("aerodrive: uploadLocalDir encrypt %s: %v", fp, encErr)
					continue
				}
				uploadSrc = encReader
			}
			s.hub.Broadcast("transfer.progress", map[string]any{
				"job_id": jobID, "name": name, "drive": drive,
				"direction": "upload", "bytes_done": 0, "bytes_total": fi.Size(),
				"parts_done": 0, "parts_total": 1, "phase": "uploading", "status": "running",
			})
			upCtx := tg.WithUploadMeta(ctx, name, mime)
			blobID, chatID, topicID, msgID, upErr := s.commitVol(upCtx, blobKind, uploadSrc)
			_ = f.Close()
			if upErr != nil || blobID == "" {
				errMsg := "Upload failed"
				if upErr != nil {
					errMsg = upErr.Error()
				}
				log.Printf("aerodrive: uploadLocalDir upload %s: %v", fp, upErr)
				s.hub.Broadcast("transfer.progress", map[string]any{
					"job_id": jobID, "name": name, "drive": drive,
					"direction": "upload", "bytes_done": 0, "bytes_total": fi.Size(),
					"phase": "failed", "status": "failed", "error_msg": errMsg,
				})
				continue
			}
			var hashVal any = hex.EncodeToString(h.Sum(nil))
			if drive == "vault" {
				hashVal = nil
			}
			pID := folderIDs[filepath.Dir(fp)]
			if pID == "" {
				pID = rootID
			}
			nodeID := uuid.NewString()
			ts := time.Now().Unix()
			tx, txErr := db.BeginTx(ctx, nil)
			if txErr != nil {
				log.Printf("aerodrive: uploadLocalDir begin tx %s: %v", fp, txErr)
				continue
			}
			if _, bErr := tx.ExecContext(ctx, `
INSERT OR IGNORE INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, blake3_hash, ref_count, dead_bytes, is_encrypted, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, 1, 0, ?, ?)`,
				blobID, blobKind, chatID, topicID, msgID, fi.Size(), hashVal, isEnc, ts); bErr != nil {
				_ = tx.Rollback()
				log.Printf("aerodrive: uploadLocalDir insert blob %s: %v", fp, bErr)
				continue
			}
			if _, nErr := tx.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at)
VALUES (?, ?, ?, 'file', ?, ?, ?, ?, 0, ?, ?)`,
				nodeID, pID, name, mime, cat, fi.Size(), blobID, ts, ts); nErr != nil {
				_ = tx.Rollback()
				log.Printf("aerodrive: uploadLocalDir insert node %s: %v", fp, nErr)
				continue
			}
			if cErr := tx.Commit(); cErr != nil {
				log.Printf("aerodrive: uploadLocalDir commit %s: %v", fp, cErr)
				continue
			}
			uploadedAny = true
			if cat == "photo" || strings.HasPrefix(mime, "image/") {
				if tf, tErr := os.Open(fp); tErr == nil {
					if thumb, gErr := thumbs.GenerateThumbnailRAM(tf); gErr == nil && len(thumb) > 0 {
						if s.thumbCache != nil {
							s.thumbCache.Put(drive, nodeID, thumb)
						}
						if s.thumbSync != nil {
							go s.thumbSync(s.baseCtx, drive, nodeID, thumb)
						}
					}
					_ = tf.Close()
				}
			}
			s.hub.Broadcast("transfer.progress", map[string]any{
				"job_id": jobID, "name": name, "drive": drive,
				"direction": "upload", "bytes_done": fi.Size(), "bytes_total": fi.Size(),
				"parts_done": 1, "parts_total": 1, "phase": "completed", "status": "completed",
			})
		}
		if uploadedAny {
			if drive == "vault" {
				s.persistVaultIfUnlocked(ctx)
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
