package api

import (
	"archive/zip"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/tg"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

// handleZipBundleUpload streams multiple multipart "file" parts into a temporary
// seekable ZIP archive (0600, deferred remove) and registers 1 zip_volume blob,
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
	bundleName := strings.TrimSpace(q.Get("bundle_name"))
	bundleName = strings.TrimSuffix(bundleName, ".zip")
	bundleName = strings.TrimSuffix(bundleName, ".ZIP")
	if bundleName == "" {
		bundleName = fmt.Sprintf("Folder_%s", time.Now().Format("20060102_150405"))
	}
	jobID := q.Get("client_job_id")
	if jobID == "" {
		jobID = q.Get("job_id")
	}
	if jobID == "" {
		jobID = uuid.NewString()
	}
	zipCtx, zipCancel := context.WithCancel(r.Context())
	s.registerDriveTransferCancel(jobID, drive, zipCancel)
	s.ramPurger.Touch()
	defer func() { zipCancel(); s.unregisterTransferCancel(jobID); s.ramPurger.PurgeNow(false) }()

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
		defer clear(vaultMK)
	}

	db, ok := s.resolveDriveDB(w, drive)
	if !ok {
		return
	}
	if uName, uErr := vfs.UniqueChildName(r.Context(), db, parentID, bundleName, true); uErr == nil {
		bundleName = uName
	}

	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_MULTIPART", "Expected multipart/form-data stream.")
		return
	}

	if s.IsOffline() {
		writeError(w, http.StatusServiceUnavailable, "OFFLINE_READ_ONLY", "Offline mode is enabled. Disable offline mode to upload files.")
		return
	}
	s.cfgMu.RLock()
	ramCap := s.cfg.RAMCapMB
	s.cfgMu.RUnlock()
	spool, tmpErr := newZipSpoolTarget(drive, "aerodrive-zip-*.zip", ramCap)
	if tmpErr != nil {
		writeError(w, http.StatusInternalServerError, "ZIP_TEMP_FAILED", tmpErr.Error())
		return
	}
	defer spool.closeFn()
	cw := &zipCountingWriter{w: spool.writer}
	zw := zip.NewWriter(cw)
	var entries []zipEntryMeta
	var emptyDirs []string
	var totalSize int64

	var pendingRelPath string
	for {
		part, nErr := mr.NextPart()
		if nErr == io.EOF {
			break
		}
		if nErr != nil {
			writeError(w, http.StatusBadRequest, "MULTIPART_READ_ERROR", nErr.Error())
			return
		}
		if part.FormName() == "empty_dir" {
			raw, _ := io.ReadAll(io.LimitReader(part, 1024))
			_ = part.Close()
			if clean := sanitizeZipRelPath(string(raw)); clean != "" {
				emptyDirs = append(emptyDirs, clean)
			}
			continue
		}
		if part.FormName() == "rel_path" {
			raw, _ := io.ReadAll(io.LimitReader(part, 1024))
			_ = part.Close()
			pendingRelPath = sanitizeZipRelPath(string(raw))
			continue
		}
		if part.FormName() != "file" {
			_ = part.Close()
			continue
		}
		name := pendingRelPath
		pendingRelPath = ""
		if name == "" {
			clean, sErr := vfs.SanitizeNodeName(filepath.Base(part.FileName()))
			if sErr != nil { _ = part.Close(); continue }
			name = clean
		}
		if pErr := s.pauseWaitFunc(zipCtx, jobID, bundleName, drive, "upload", totalSize)(); pErr != nil {
			_ = part.Close()
			s.emitZipStatus(jobID, bundleName, drive, "cancelled")
			return
		}
		hdr := &zip.FileHeader{Name: name, Method: zip.Store}
		hdr.Modified = time.Now()
		fw, dataOff, cErr := createZipHeaderWithOffset(zw, cw, hdr)
		if cErr != nil {
			_ = part.Close()
			writeError(w, http.StatusInternalServerError, "ZIP_CREATE_FAILED", cErr.Error())
			return
		}
		written, cpErr := io.Copy(fw, ctxCancelReader{ctx: zipCtx, r: part})
		_ = part.Close()
		if cpErr != nil {
			writeError(w, http.StatusInternalServerError, "ZIP_WRITE_FAILED", cpErr.Error())
			return
		}
		entries = append(entries, zipEntryMeta{nodeID: uuid.NewString(), name: name, size: written, offset: dataOff, method: hdr.Method})
		totalSize += written
	}

	if len(entries) == 0 && len(emptyDirs) == 0 {
		writeError(w, http.StatusBadRequest, "MISSING_FILES", "No 'file' parts found in bundle.")
		return
	}
	zipFolderID := uuid.NewString()
	writeZipBundleManifest(zw, zipFolderID, parentID, bundleName, entries, emptyDirs)
	if err := zw.Close(); err != nil {
		writeError(w, http.StatusInternalServerError, "ZIP_CLOSE_FAILED", err.Error())
		return
	}

	var zipFileSize int64
	var seekR io.ReadSeeker
	entries, zipFileSize, seekR, err = readSpoolZipEntries(spool, vfs.ZipManifestEntryName, entries)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "ZIP_OFFSET_FAILED", err.Error())
		return
	}
	if zipFileSize > splitPartBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "ZIP_TOO_LARGE", "Bundled folder exceeds 1.9 GB limit; upload individual files instead.")
		return
	}

	var (
		blobID, blobKind string
		chatID, topicID, msgID int64
	)
	zipBytes, isEnc := zipFileSize, 0
	blobKind = "zip_volume"
	if s.commitVol != nil {
		counter := &countingReader{
			r:          seekR,
			waitPaused: s.pauseWaitFunc(zipCtx, jobID, bundleName, drive, "upload", zipBytes),
			onTick: func(done int64, speedBps int64) {
				var ms runtime.MemStats
				runtime.ReadMemStats(&ms)
				s.hub.Broadcast("transfer.progress", map[string]any{
					"job_id": jobID, "name": bundleName, "drive": drive,
					"direction": "upload", "bytes_done": done, "bytes_total": zipBytes,
					"speed_bps": speedBps, "ram_used_bytes": ms.HeapAlloc,
					"parts_done": 0, "parts_total": 1, "phase": "uploading", "status": "running",
				})
			},
		}
		var uploadSrc io.Reader = counter
		if drive == "vault" {
			blobKind = "vault_volume"
			isEnc = 1
			encReader, encErr := crypto.NewADVCEncryptReader(counter, vaultMK)
			if encErr != nil {
				writeError(w, http.StatusInternalServerError, "VAULT_ENCRYPT_FAILED", encErr.Error())
				return
			}
			uploadSrc = encReader
		}
		_, _ = seekR.Seek(0, io.SeekStart)
		upCtx := tg.WithUploadMeta(zipCtx, bundleName, "application/zip")
		upCtx = attachNodeUploadCaption(upCtx, db, drive, vaultMK, tg.CaptionMeta{
			NodeID: zipFolderID, ParentID: parentID, Name: bundleName, NodeType: "zip_folder", MimeType: "application/zip", Size: totalSize,
		})
		var cErr error
		blobID, chatID, topicID, msgID, cErr = s.commitVol(upCtx, blobKind, uploadSrc)
		if cErr != nil || s.abortIfCancelledWithOrphanCleanup(zipCtx, chatID, msgID) {
			if cErr == nil || errors.Is(cErr, context.Canceled) || zipCtx.Err() == context.Canceled {
				s.emitZipStatus(jobID, bundleName, drive, "cancelled")
				return
			}
			writeError(w, http.StatusBadGateway, "TELEGRAM_UPLOAD_FAILED", cErr.Error())
			return
		}
	}

	rollbackBlob := func() {
		if chatID != 0 && msgID > 0 {
			s.deleteTelegramBlobs(context.Background(), []vfs.TelegramBlobRef{{ChannelID: chatID, MessageID: msgID}})
		}
	}
	tx, err := db.BeginTx(r.Context(), nil)
	if err != nil {
		rollbackBlob()
		writeError(w, http.StatusInternalServerError, "TX_BEGIN_FAILED", err.Error())
		return
	}
	defer func() { _ = tx.Rollback() }()
	if uName, uErr := vfs.UniqueChildNameTx(r.Context(), tx, parentID, bundleName, true); uErr == nil {
		bundleName = uName
	}
	now := time.Now().Unix()
	var nullableBlob sql.NullString
	if blobID != "" {
		if _, err := tx.ExecContext(r.Context(), `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, blake3_hash, ref_count, dead_bytes, is_encrypted, created_at)
VALUES (?, ?, ?, ?, ?, ?, NULL, 1, 0, ?, ?)`,
			blobID, blobKind, chatID, topicID, msgID, zipBytes, isEnc, now); err != nil {
			rollbackBlob()
			writeError(w, http.StatusInternalServerError, "BLOB_INSERT_FAILED", err.Error())
			return
		}
		nullableBlob = sql.NullString{String: blobID, Valid: true}
	}
	if _, err := tx.ExecContext(r.Context(), `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at)
VALUES (?, ?, ?, 'zip_folder', 'application/zip', 'other', ?, ?, 0, ?, ?)`,
		zipFolderID, parentID, bundleName, totalSize, nullableBlob, now, now); err != nil {
		rollbackBlob()
		writeError(w, http.StatusInternalServerError, "ZIP_FOLDER_INSERT_FAILED", err.Error())
		return
	}
	if err := insertNestedZipEntries(r.Context(), tx, zipFolderID, nullableBlob, entries, now); err != nil {
		rollbackBlob()
		writeError(w, http.StatusInternalServerError, "ZIP_ENTRY_INSERT_FAILED", err.Error())
		return
	}
	if len(emptyDirs) > 0 {
		if err := insertEmptySubfolders(r.Context(), tx, zipFolderID, emptyDirs, now); err != nil {
			rollbackBlob()
			writeError(w, http.StatusInternalServerError, "ZIP_EMPTY_DIR_FAILED", err.Error())
			return
		}
	}
	if err := tx.Commit(); err != nil {
		rollbackBlob()
		writeError(w, http.StatusInternalServerError, "TX_COMMIT_FAILED", err.Error())
		return
	}
	if drive == "vault" {
		s.persistVaultIfUnlocked(r.Context())
	}
	s.markDriveDirty(drive)

	s.hub.Broadcast("transfer.progress", map[string]any{
		"job_id": jobID, "name": bundleName, "drive": drive, "direction": "upload",
		"bytes_done": totalSize, "bytes_total": totalSize, "parts_done": 1, "parts_total": 1,
		"phase": "completed", "status": "completed",
	})
	writeJSON(w, http.StatusCreated, map[string]any{"node_id": zipFolderID, "entries": len(entries)})
}
