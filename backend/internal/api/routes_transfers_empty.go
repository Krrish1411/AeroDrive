package api

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func (s *Server) handleEmptyOrLargeStreamUpload(
	w http.ResponseWriter,
	ctx context.Context,
	db *sql.DB,
	drive, parentID, fileName, jobID string,
	hintTotal int64,
	part io.Reader,
	vaultMK, thumbWebP []byte,
	startVaultEpochOpt ...uint64,
) (handled bool, reader io.Reader) {
	var startVaultEpoch uint64
	if len(startVaultEpochOpt) > 0 {
		startVaultEpoch = startVaultEpochOpt[0]
	}
	if s.commitVol == nil {
		return false, part
	}
	var src io.Reader = part
	if hintTotal <= 0 {
		br := bufio.NewReaderSize(part, 64*1024)
		if _, peekErr := br.Peek(1); peekErr != nil {
			if errors.Is(peekErr, io.EOF) {
				s.commitEmptyFileNode(w, ctx, db, drive, parentID, fileName, jobID, startVaultEpoch)
				return true, nil
			}
			writeError(w, http.StatusBadRequest, "UPLOAD_STREAM_READ_FAILED", peekErr.Error())
			return true, nil
		}
		src = br
	} else if hintTotal <= splitPartBytes {
		return false, part
	}
	nodeID, mpErr := s.uploadMultiPartStream(ctx, multiPartUploadReq{
		drive: drive, parentID: parentID, fileName: fileName,
		mimeType: inferMimeType(fileName), cat: inferCategory(fileName),
		jobID: jobID, totalSize: hintTotal, db: db, src: src,
		vaultMK: vaultMK, thumbWebP: thumbWebP, startVaultEpoch: startVaultEpoch,
	})
	if mpErr != nil {
		writeError(w, http.StatusBadGateway, "TELEGRAM_UPLOAD_FAILED", mpErr.Error())
		return true, nil
	}
	writeJSON(w, http.StatusCreated, map[string]any{"node_id": nodeID, "deduped": false})
	return true, nil
}

func (s *Server) commitEmptyFileNode(
	w http.ResponseWriter,
	ctx context.Context,
	db *sql.DB,
	drive, parentID, fileName, jobID string,
	startVaultEpoch uint64,
) {
	if drive == "vault" && (s.vaultHolder == nil || !s.vaultHolder.IsUnlocked() || (startVaultEpoch > 0 && s.VaultEpoch() != startVaultEpoch)) {
		writeError(w, http.StatusLocked, "ERR_VAULT_LOCKED", "Vault is locked.")
		return
	}
	mimeType := inferMimeType(fileName)
	cat := inferCategory(fileName)
	nodeID := uuid.NewString()
	now := time.Now().Unix()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_TX_FAILED", err.Error())
		return
	}
	defer func() { _ = tx.Rollback() }()
	if uName, uErr := vfs.UniqueChildNameTx(ctx, tx, parentID, fileName, false); uErr == nil {
		fileName = uName
	}
	if _, err := tx.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at)
VALUES (?, ?, ?, 'file', ?, ?, 0, NULL, 0, ?, ?)`,
		nodeID, parentID, fileName, mimeType, cat, now, now); err != nil {
		writeError(w, http.StatusInternalServerError, "NODE_INSERT_FAILED", err.Error())
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "DB_COMMIT_FAILED", err.Error())
		return
	}
	if !s.mustPersistVault(w, ctx, drive) {
		return
	}
	s.markDriveDirty(drive)
	s.hub.Broadcast("drive.refresh", map[string]any{"drive": drive})
	if jobID == "" {
		jobID = nodeID
	}
	s.hub.Broadcast("transfer.progress", map[string]any{
		"job_id": jobID, "name": fileName, "drive": drive, "direction": "upload",
		"bytes_done": 0, "bytes_total": 0, "parts_done": 1, "parts_total": 1,
		"phase": "completed", "status": "completed",
	})
	writeJSON(w, http.StatusCreated, map[string]any{"node_id": nodeID, "deduped": false})
}

func (s *Server) commitEmptyLocalFileNode(ctx context.Context, db *sql.DB, drive, parentID, name, mime, cat, jobID string) error {
	nodeID := uuid.NewString()
	now := time.Now().Unix()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if uName, uErr := vfs.UniqueChildNameTx(ctx, tx, parentID, name, false); uErr == nil {
		name = uName
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at) VALUES (?, ?, ?, 'file', ?, ?, 0, NULL, 0, ?, ?)`, nodeID, parentID, name, mime, cat, now, now); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if drive == "vault" {
		if err := s.persistVaultIfUnlocked(ctx); err != nil {
			return err
		}
	}
	s.markDriveDirty(drive)
	s.hub.Broadcast("transfer.progress", map[string]any{"job_id": jobID, "name": name, "drive": drive, "direction": "upload", "bytes_done": 0, "bytes_total": 0, "parts_done": 1, "parts_total": 1, "phase": "completed", "status": "completed"})
	return nil
}

func (s *Server) cleanupOrphanTelegramMsg(chatID, msgID int64) {
	if chatID != 0 && msgID > 0 {
		s.deleteTelegramBlobs(context.Background(), []vfs.TelegramBlobRef{{ChannelID: chatID, MessageID: msgID}})
	}
}
