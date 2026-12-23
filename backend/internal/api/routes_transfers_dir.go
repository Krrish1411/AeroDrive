package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/krrish1411/aerodrive/backend/internal/tg"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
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
		return
	}
	if s.commitVol == nil {
		writeError(w, http.StatusServiceUnavailable, "STORAGE_NOT_CONFIGURED", "Telegram storage channel not configured")
		return
	}

	rootNode, err := vfs.CreateFolder(r.Context(), db, parentID, filepath.Base(dirPath), "")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}
	rootID := rootNode.ID

	folderIDs := map[string]string{dirPath: rootID}
	var filePaths []string
	_ = filepath.WalkDir(dirPath, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || p == dirPath {
			return nil
		}
		if d.IsDir() {
			pID := folderIDs[filepath.Dir(p)]
			if pID == "" {
				pID = rootID
			}
			fNode, cErr := vfs.CreateFolder(r.Context(), db, pID, d.Name(), "")
			if cErr == nil && fNode.ID != "" {
				folderIDs[p] = fNode.ID
			}
			return nil
		}
		filePaths = append(filePaths, p)
		return nil
	})

	go func() {
		ctx, cancel := context.WithTimeout(s.baseCtx, 30*time.Minute)
		defer cancel()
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
				continue
			}
			name := filepath.Base(fp)
			mime := inferMimeType(name)
			h := sha256.New()
			tr := io.TeeReader(f, h)
			upCtx := tg.WithUploadMeta(ctx, name, mime)
			blobID, chatID, topicID, msgID, upErr := s.commitVol(upCtx, "single_file", tr)
			_ = f.Close()
			if upErr != nil || blobID == "" {
				continue
			}
			hashHex := hex.EncodeToString(h.Sum(nil))
			pID := folderIDs[filepath.Dir(fp)]
			if pID == "" {
				pID = rootID
			}
			ts := time.Now().Unix()
			tx, txErr := db.BeginTx(ctx, nil)
			if txErr != nil {
				continue
			}
			_, _ = tx.ExecContext(ctx, `INSERT OR IGNORE INTO blobs (id, sha256, kind, chat_id, topic_id, msg_id, total_size, created_at) VALUES (?, ?, 'single_file', ?, ?, ?, ?, ?)`,
				blobID, hashHex, chatID, topicID, msgID, fi.Size(), ts)
			_, _ = tx.ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, created_at, updated_at) VALUES (?, ?, ?, 'file', ?, ?, ?, ?, ?, ?)`,
				uuid.NewString(), pID, name, mime, inferCategory(mime), fi.Size(), blobID, ts, ts)
			_ = tx.Commit()
		}
		if s.cloudSync != nil {
			s.cloudSync.MarkDirty(drive)
		}
	}()

	writeJSON(w, http.StatusAccepted, map[string]any{
		"ok":             true,
		"root_folder_id": rootID,
		"queued_files":   len(filePaths),
	})
}
