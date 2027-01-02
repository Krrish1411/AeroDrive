package api

import (
	"context"
	"database/sql"
	"net/http"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

type zipBundleCommitParams struct {
	ctx         context.Context
	db          *sql.DB
	drive       string
	jobID       string
	parentID    string
	zipFolderID string
	bundleName  string
	blobID      string
	blobKind    string
	chatID      int64
	topicID     int64
	msgID       int64
	zipBytes    int64
	totalSize   int64
	isEnc           int
	entries         []zipEntryMeta
	emptyDirs       []string
	startVaultEpoch uint64
}

func (s *Server) commitZipBundleUpload(w http.ResponseWriter, p zipBundleCommitParams) {
	rollbackBlob := func() {
		if p.chatID != 0 && p.msgID > 0 {
			s.deleteTelegramBlobs(context.Background(), []vfs.TelegramBlobRef{{ChannelID: p.chatID, MessageID: p.msgID}})
		}
	}
	if p.ctx.Err() != nil {
		rollbackBlob()
		s.emitZipStatus(p.jobID, p.bundleName, p.drive, "cancelled")
		writeError(w, 499, "UPLOAD_CANCELLED", "Upload cancelled.")
		return
	}
	tx, err := p.db.BeginTx(p.ctx, nil)
	if err != nil {
		rollbackBlob()
		writeError(w, http.StatusInternalServerError, "TX_BEGIN_FAILED", err.Error())
		return
	}
	defer func() { _ = tx.Rollback() }()
	bundleName := p.bundleName
	if uName, uErr := vfs.UniqueChildNameTx(p.ctx, tx, p.parentID, bundleName, true); uErr == nil {
		bundleName = uName
	}
	now := time.Now().Unix()
	var nullableBlob sql.NullString
	if p.blobID != "" {
		if _, err := tx.ExecContext(p.ctx, `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, blake3_hash, ref_count, dead_bytes, is_encrypted, created_at)
VALUES (?, ?, ?, ?, ?, ?, NULL, 1, 0, ?, ?)`,
			p.blobID, p.blobKind, p.chatID, p.topicID, p.msgID, p.zipBytes, p.isEnc, now); err != nil {
			rollbackBlob()
			writeError(w, http.StatusInternalServerError, "BLOB_INSERT_FAILED", err.Error())
			return
		}
		nullableBlob = sql.NullString{String: p.blobID, Valid: true}
	}
	if _, err := tx.ExecContext(p.ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at)
VALUES (?, ?, ?, 'zip_folder', 'application/zip', 'other', ?, ?, 0, ?, ?)`,
		p.zipFolderID, p.parentID, bundleName, p.totalSize, nullableBlob, now, now); err != nil {
		rollbackBlob()
		writeError(w, http.StatusInternalServerError, "ZIP_FOLDER_INSERT_FAILED", err.Error())
		return
	}
	if err := insertNestedZipEntries(p.ctx, tx, p.zipFolderID, nullableBlob, p.entries, now); err != nil {
		rollbackBlob()
		writeError(w, http.StatusInternalServerError, "ZIP_ENTRY_INSERT_FAILED", err.Error())
		return
	}
	if len(p.emptyDirs) > 0 {
		if err := insertEmptySubfolders(p.ctx, tx, p.zipFolderID, p.emptyDirs, now); err != nil {
			rollbackBlob()
			writeError(w, http.StatusInternalServerError, "ZIP_EMPTY_DIR_FAILED", err.Error())
			return
		}
	}
	if p.drive == "vault" && (s.vaultHolder == nil || !s.vaultHolder.IsUnlocked() || s.VaultEpoch() != p.startVaultEpoch) {
		rollbackBlob()
		s.emitZipStatus(p.jobID, bundleName, p.drive, "failed")
		writeError(w, http.StatusLocked, "ERR_VAULT_LOCKED", "Vault was locked during upload.")
		return
	}
	if p.ctx.Err() != nil {
		rollbackBlob()
		s.emitZipStatus(p.jobID, bundleName, p.drive, "cancelled")
		writeError(w, 499, "UPLOAD_CANCELLED", "Upload cancelled.")
		return
	}
	if err := tx.Commit(); err != nil {
		rollbackBlob()
		writeError(w, http.StatusInternalServerError, "TX_COMMIT_FAILED", err.Error())
		return
	}
	if !s.mustPersistVault(w, p.ctx, p.drive) {
		return
	}
	s.markDriveDirty(p.drive)
	s.hub.Broadcast("drive.refresh", map[string]any{"drive": p.drive})
	s.hub.Broadcast("transfer.progress", map[string]any{
		"job_id": p.jobID, "name": bundleName, "drive": p.drive, "direction": "upload",
		"bytes_done": p.totalSize, "bytes_total": p.totalSize, "parts_done": 1, "parts_total": 1,
		"phase": "completed", "status": "completed",
	})
	writeJSON(w, http.StatusCreated, map[string]any{"node_id": p.zipFolderID, "entries": len(p.entries)})
}
