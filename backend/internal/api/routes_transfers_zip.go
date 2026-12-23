package api

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	"github.com/krrish1411/aerodrive/backend/internal/tg"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

type zipEntryMeta struct {
	name   string
	size   int64
	offset int64
}

// handleZipBundleUpload streams multiple multipart "file" parts into an in-memory
// seekable ZIP archive (zero SSD temp files) and registers 1 zip_volume blob,
// 1 zip_folder node, and N zip_entry nodes in a single atomic SQLite transaction.
func (s *Server) handleZipBundleUpload(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	drive := q.Get("drive")
	if drive == "" {
		drive = "normal"
	}
	parentID := q.Get("parent_id")
	if parentID == "" {
		if drive == "vault" {
			parentID = vfs.VaultRootID
		} else {
			parentID = vfs.NormalRootID
		}
	}
	bundleName := q.Get("bundle_name")
	if bundleName == "" {
		bundleName = fmt.Sprintf("Archive_%s.zip", time.Now().Format("20060102_150405"))
	}
	jobID := q.Get("client_job_id")
	if jobID == "" {
		jobID = q.Get("job_id")
	}

	db, ok := s.resolveDriveDB(w, drive)
	if !ok {
		return
	}

	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_MULTIPART", "Expected multipart/form-data stream.")
		return
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	var entries []zipEntryMeta
	var totalSize int64

	for {
		part, nErr := mr.NextPart()
		if nErr == io.EOF {
			break
		}
		if nErr != nil {
			writeError(w, http.StatusBadRequest, "MULTIPART_READ_ERROR", nErr.Error())
			return
		}
		if part.FormName() != "file" {
			_ = part.Close()
			continue
		}
		name := filepath.Base(part.FileName())
		if name == "" || name == "." {
			_ = part.Close()
			continue
		}
		hdr := &zip.FileHeader{Name: name, Method: zip.Store}
		hdr.Modified = time.Now()
		fw, cErr := zw.CreateHeader(hdr)
		if cErr != nil {
			_ = part.Close()
			writeError(w, http.StatusInternalServerError, "ZIP_CREATE_FAILED", cErr.Error())
			return
		}
		written, cpErr := io.Copy(fw, part)
		_ = part.Close()
		if cpErr != nil {
			writeError(w, http.StatusInternalServerError, "ZIP_WRITE_FAILED", cpErr.Error())
			return
		}
		entries = append(entries, zipEntryMeta{name: name, size: written, offset: int64(buf.Len())})
		totalSize += written
	}

	if len(entries) == 0 {
		writeError(w, http.StatusBadRequest, "MISSING_FILES", "No 'file' parts found in bundle.")
		return
	}
	if err := zw.Close(); err != nil {
		writeError(w, http.StatusInternalServerError, "ZIP_CLOSE_FAILED", err.Error())
		return
	}

	var (
		blobID  string
		chatID  int64
		topicID int64
		msgID   int64
	)
	if s.commitVol != nil {
		upCtx := tg.WithUploadMeta(r.Context(), bundleName, "application/zip")
		var cErr error
		blobID, chatID, topicID, msgID, cErr = s.commitVol(upCtx, "zip_volume", bytes.NewReader(buf.Bytes()))
		if cErr != nil {
			writeError(w, http.StatusBadGateway, "TELEGRAM_UPLOAD_FAILED", cErr.Error())
			return
		}
	}

	tx, err := db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "TX_BEGIN_FAILED", err.Error())
		return
	}
	defer func() { _ = tx.Rollback() }()

	now := time.Now().Unix()
	var nullableBlob sql.NullString
	if blobID != "" {
		if _, err := tx.ExecContext(r.Context(), `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, blake3_hash, ref_count, dead_bytes, is_encrypted, created_at)
VALUES (?, 'zip_volume', ?, ?, ?, ?, NULL, 1, 0, 0, ?)`,
			blobID, chatID, topicID, msgID, int64(buf.Len()), now); err != nil {
			writeError(w, http.StatusInternalServerError, "BLOB_INSERT_FAILED", err.Error())
			return
		}
		nullableBlob = sql.NullString{String: blobID, Valid: true}
	}

	zipFolderID := uuid.NewString()
	if _, err := tx.ExecContext(r.Context(), `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at)
VALUES (?, ?, ?, 'zip_folder', 'application/zip', 'archive', ?, ?, 0, ?, ?)`,
		zipFolderID, parentID, bundleName, totalSize, nullableBlob, now, now); err != nil {
		writeError(w, http.StatusInternalServerError, "ZIP_FOLDER_INSERT_FAILED", err.Error())
		return
	}

	for _, e := range entries {
		entryID := uuid.NewString()
		if _, err := tx.ExecContext(r.Context(), `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, zip_offset, zip_comp_size, zip_comp_method, is_trashed, created_at, updated_at)
VALUES (?, ?, ?, 'zip_entry', ?, ?, ?, ?, ?, ?, 0, 0, ?, ?)`,
			entryID, zipFolderID, e.name, inferMimeType(e.name), inferCategory(e.name), e.size, nullableBlob, e.offset, e.size, now, now); err != nil {
			writeError(w, http.StatusInternalServerError, "ZIP_ENTRY_INSERT_FAILED", err.Error())
			return
		}
	}

	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "TX_COMMIT_FAILED", err.Error())
		return
	}
	s.markDriveDirty(drive)

	if jobID == "" {
		jobID = zipFolderID
	}
	s.hub.Broadcast("transfer.progress", map[string]any{
		"job_id":      jobID,
		"name":        bundleName,
		"drive":       drive,
		"direction":   "upload",
		"bytes_done":  totalSize,
		"bytes_total": totalSize,
		"parts_done":  1,
		"parts_total": 1,
		"phase":       "completed",
		"status":      "completed",
	})
	writeJSON(w, http.StatusCreated, map[string]any{"node_id": zipFolderID, "entries": len(entries)})
}
