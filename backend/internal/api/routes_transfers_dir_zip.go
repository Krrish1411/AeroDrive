package api

import (
	"archive/zip"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/tg"
)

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
	_ = filepath.WalkDir(dirPath, func(p string, d fs.DirEntry, wErr error) error {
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
	writeJSON(w, http.StatusOK, map[string]any{
		"name":        name,
		"file_count":  count,
		"total_bytes": totalBytes,
	})
}

func (s *Server) startLocalDirZipUpload(
	drive, parentID, dirPath, folderName string,
	db *sql.DB,
	vaultMK []byte,
	filePaths []string,
) string {
	zipName := folderName + ".zip"
	jobID := uuid.NewString()
	zipNodeID := uuid.NewString()
	var totalBytes int64
	for _, fp := range filePaths {
		if fi, err := os.Stat(fp); err == nil && !fi.IsDir() {
			totalBytes += fi.Size()
		}
	}

	go func() {
		defer clear(vaultMK)
		ctx, cancel := context.WithCancel(s.baseCtx)
		defer cancel()
		s.hub.Broadcast("transfer.progress", map[string]any{
			"job_id": jobID, "name": zipName, "drive": drive,
			"direction": "upload", "bytes_done": 0, "bytes_total": totalBytes,
			"phase": "uploading", "status": "running",
		})

		pr, pw := io.Pipe()
		type entryRec struct {
			name   string
			size   int64
			offset int64
		}
		var entries []entryRec
		writeErrCh := make(chan error, 1)
		go func() {
			zw := zip.NewWriter(pw)
			var err error
			for _, fp := range filePaths {
				fi, sErr := os.Stat(fp)
				if sErr != nil || fi.IsDir() {
					continue
				}
				rel, rErr := filepath.Rel(dirPath, fp)
				if rErr != nil {
					rel = filepath.Base(fp)
				}
				rel = filepath.ToSlash(rel)
				hdr := &zip.FileHeader{Name: rel, Method: zip.Store}
				hdr.SetModTime(fi.ModTime())
				ew, cErr := zw.CreateHeader(hdr)
				if cErr != nil {
					err = cErr
					break
				}
				f, oErr := os.Open(fp)
				if oErr != nil {
					err = oErr
					break
				}
				_, copyErr := io.Copy(ew, f)
				_ = f.Close()
				if copyErr != nil {
					err = copyErr
					break
				}
				entries = append(entries, entryRec{name: rel, size: fi.Size()})
			}
			if closeErr := zw.Close(); err == nil {
				err = closeErr
			}
			_ = pw.CloseWithError(err)
			writeErrCh <- err
		}()

		var uploadReader io.Reader = pr
		kind := "zip_volume"
		if drive == "vault" {
			kind = "vault_volume"
			encR, encErr := crypto.NewADVCEncryptReader(pr, vaultMK)
			if encErr != nil {
				_ = pr.Close()
				s.hub.Broadcast("transfer.progress", map[string]any{
					"job_id": jobID, "name": zipName, "drive": drive,
					"direction": "upload", "bytes_done": 0, "bytes_total": totalBytes,
					"phase": "failed", "status": "failed", "error_msg": encErr.Error(),
				})
				return
			}
			uploadReader = encR
		}

		upCtx := tg.WithUploadMeta(ctx, zipName, "application/zip")
		blobRef, chID, topicID, msgID, uErr := s.commitVol(upCtx, kind, uploadReader)
		_ = pr.Close()
		wErr := <-writeErrCh
		if uErr != nil || wErr != nil {
			errMsg := "ZIP upload failed"
			if uErr != nil {
				errMsg = uErr.Error()
			} else if wErr != nil {
				errMsg = wErr.Error()
			}
			s.hub.Broadcast("transfer.progress", map[string]any{
				"job_id": jobID, "name": zipName, "drive": drive,
				"direction": "upload", "bytes_done": 0, "bytes_total": totalBytes,
				"phase": "failed", "status": "failed", "error_msg": errMsg,
			})
			return
		}

		ts := time.Now().Unix()
		blobID := uuid.NewString()
		_, _ = db.ExecContext(ctx, `
INSERT INTO blobs (id, kind, blake3_hash, total_size_bytes, ref_count, storage_type, channel_id, topic_id, message_ids_json, created_at)
VALUES (?, ?, ?, ?, 1, 'telegram', ?, ?, ?, ?)`,
			blobID, kind, "", totalBytes, chID, topicID, `["`+blobRef+`"]`, ts)
		_, _ = db.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at)
VALUES (?, ?, ?, 'zip_folder', 'application/zip', 'archive', ?, ?, 0, ?, ?)`,
			zipNodeID, parentID, folderName, totalBytes, blobID, ts, ts)
		for _, er := range entries {
			_, _ = db.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, zip_entry_offset, is_trashed, created_at, updated_at)
VALUES (?, ?, ?, 'zip_entry', ?, ?, ?, ?, ?, 0, ?, ?)`,
				uuid.NewString(), zipNodeID, er.name, inferMimeType(er.name), inferCategory(er.name), er.size, blobID, er.offset, ts, ts)
		}
		if drive == "vault" {
			s.persistVaultIfUnlocked(ctx)
		}
		s.markDriveDirty(drive)
		s.hub.Broadcast("transfer.progress", map[string]any{
			"job_id": jobID, "name": zipName, "drive": drive,
			"direction": "upload", "bytes_done": totalBytes, "bytes_total": totalBytes,
			"parts_done": 1, "parts_total": 1, "phase": "completed", "status": "completed",
		})
		s.hub.Broadcast("drive.refresh", map[string]any{"drive": drive})
		_ = msgID
	}()

	return zipNodeID
}
