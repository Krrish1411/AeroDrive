package api

import (
	"context"
	"database/sql"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

const emptyUploadBlake3Hex = "af1349b9f5f9a1a6a0404dea36dcc9499bcb25c9adc112b7cc9a93cae41f3262"

type uploadCommitParams struct {
	ctx       context.Context
	drive     string
	db        *sql.DB
	parentID  string
	fileName  string
	mimeType  string
	cat       string
	jobID     string
	nodeID    string
	blobID    string
	chatID    int64
	topicID   int64
	msgID     int64
	hashHex         string
	sizeBytes       int64
	thumbWebP       []byte
	startVaultEpoch uint64
}

func (s *Server) commitUploadedNode(w http.ResponseWriter, r *http.Request, p uploadCommitParams) {
	drive, db, parentID, fileName := p.drive, p.db, p.parentID, p.fileName
	mimeType, cat, jobID, blobID := p.mimeType, p.cat, p.jobID, p.blobID
	chatID, topicID, msgID, hashHex := p.chatID, p.topicID, p.msgID, p.hashHex
	sizeBytes, thumbWebP := p.sizeBytes, p.thumbWebP
	commitCtx := p.ctx
	if commitCtx == nil {
		commitCtx = r.Context()
	}
	if blobID != "" && (chatID == 0 || msgID <= 0) {
		writeError(w, http.StatusBadGateway, "TELEGRAM_UPLOAD_INCOMPLETE", "Telegram did not confirm uploaded message.")
		return
	}
	if commitCtx.Err() != nil {
		if chatID != 0 && msgID > 0 {
			s.deleteTelegramBlobs(context.Background(), []vfs.TelegramBlobRef{{ChannelID: chatID, MessageID: msgID}})
		}
		writeError(w, 499, "UPLOAD_CANCELLED", "Upload cancelled.")
		return
	}
	committed := false
	reused := false
	defer func() {
		if !committed && !reused && blobID != "" && chatID != 0 && msgID > 0 {
			s.deleteTelegramBlobs(context.Background(), []vfs.TelegramBlobRef{{ChannelID: chatID, MessageID: msgID}})
		}
	}()
	nodeID := p.nodeID
	if nodeID == "" {
		nodeID = uuid.NewString()
	}
	now := time.Now().Unix()

	tx, err := db.BeginTx(commitCtx, nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_TX_FAILED", err.Error())
		return
	}
	defer func() { _ = tx.Rollback() }()

	var nullableBlob sql.NullString
	deduped := false
	if blobID != "" {
		blobKind := "individual"
		isEnc := 0
		var hashVal any = hashHex
		if drive == "vault" {
			blobKind = "vault_volume"
			isEnc = 1
			hashVal = nil
		}

		dupMsgID := msgID
		dupChatID := chatID
		if blobKind == "individual" && hashHex != "" && hashHex != emptyUploadBlake3Hex {
			var existingID string
			if qErr := tx.QueryRowContext(commitCtx, `
SELECT id FROM blobs
WHERE kind = 'individual' AND blake3_hash = ?
  AND channel_id != 0 AND message_id > 0 AND size_bytes > 0 AND ref_count > 0
  AND EXISTS (SELECT 1 FROM nodes n WHERE n.blob_id = blobs.id AND n.is_trashed = 0)
LIMIT 1`, hashHex).Scan(&existingID); qErr == nil && existingID != "" {
				if _, uErr := tx.ExecContext(commitCtx, `UPDATE blobs SET ref_count = ref_count + 1 WHERE id = ?`, existingID); uErr != nil {
					writeError(w, http.StatusInternalServerError, "BLOB_REF_UPDATE_FAILED", uErr.Error())
					return
				}
				blobID = existingID
				reused = true
				deduped = true
			}
		}

		if !reused {
			if _, bErr := tx.ExecContext(commitCtx, `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, blake3_hash, ref_count, dead_bytes, is_encrypted, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, 1, 0, ?, ?)`,
				blobID, blobKind, chatID, topicID, msgID, sizeBytes, hashVal, isEnc, now); bErr != nil {
				writeError(w, http.StatusInternalServerError, "BLOB_INSERT_FAILED", bErr.Error())
				return
			}
		}
		nullableBlob = sql.NullString{String: blobID, Valid: true}
		if reused && dupChatID != 0 && dupMsgID > 0 {
			defer func(ch int64, mid int64) {
				s.deleteTelegramBlobs(context.Background(), []vfs.TelegramBlobRef{{ChannelID: ch, MessageID: mid}})
			}(dupChatID, dupMsgID)
		}
	}

	if uName, uErr := vfs.UniqueChildNameTx(commitCtx, tx, parentID, fileName, false); uErr == nil {
		fileName = uName
	}
	thumbSize := len(thumbWebP)
	var tBlobVal any
	var tOff int64
	if deduped && thumbSize == 0 && nullableBlob.Valid {
		var sBlob sql.NullString
		var sOff, sSize int64
		if tx.QueryRowContext(commitCtx, `
SELECT thumb_blob_id, thumb_offset, thumb_size FROM nodes
WHERE blob_id = ? AND node_type != 'zip_entry' AND thumb_blob_id IS NOT NULL AND thumb_size > 0 LIMIT 1`,
			nullableBlob.String).Scan(&sBlob, &sOff, &sSize) == nil && sBlob.Valid && sSize > 0 {
			tBlobVal = sBlob.String
			tOff = sOff
			thumbSize = int(sSize)
		}
	}
	if _, err := tx.ExecContext(commitCtx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, thumb_blob_id, thumb_offset, thumb_size, is_trashed, created_at, updated_at)
VALUES (?, ?, ?, 'file', ?, ?, ?, ?, ?, ?, ?, 0, ?, ?)`,
		nodeID, parentID, fileName, mimeType, cat, sizeBytes, nullableBlob, tBlobVal, tOff, thumbSize, now, now); err != nil {
		writeError(w, http.StatusInternalServerError, "NODE_INSERT_FAILED", err.Error())
		return
	}
	if commitCtx.Err() != nil {
		writeError(w, 499, "UPLOAD_CANCELLED", "Upload cancelled.")
		return
	}
	if drive == "vault" && (s.vaultHolder == nil || !s.vaultHolder.IsUnlocked() || s.VaultEpoch() != p.startVaultEpoch) {
		clear(thumbWebP)
		writeError(w, http.StatusLocked, "ERR_VAULT_LOCKED", "Vault was locked during upload.")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "DB_COMMIT_FAILED", err.Error())
		return
	}
	committed = true
	if len(thumbWebP) > 0 {
		vaultLive := drive != "vault" || (s.vaultHolder != nil && s.vaultHolder.IsUnlocked() && s.VaultEpoch() == p.startVaultEpoch)
		if vaultLive {
			if s.thumbCache != nil {
				s.thumbCache.Put(drive, nodeID, append([]byte(nil), thumbWebP...))
			}
			if s.thumbSync != nil {
				cp := append([]byte(nil), thumbWebP...)
				ep := p.startVaultEpoch
				go func() {
					if drive == "vault" && (s.vaultHolder == nil || !s.vaultHolder.IsUnlocked() || s.VaultEpoch() != ep) {
						clear(cp)
						return
					}
					s.thumbSync(s.baseCtx, drive, nodeID, cp)
				}()
			}
		}
		if drive == "vault" {
			clear(thumbWebP)
		}
	}
	if drive == "vault" {
		s.persistVaultIfUnlocked(r.Context())
	}
	s.markDriveDirty(drive)
	s.hub.Broadcast("drive.refresh", map[string]any{"drive": drive})

	if jobID == "" {
		jobID = nodeID
	}
	s.hub.Broadcast("transfer.progress", map[string]any{
		"job_id":      jobID,
		"name":        fileName,
		"drive":       drive,
		"direction":   "upload",
		"bytes_done":  sizeBytes,
		"bytes_total": sizeBytes,
		"parts_done":  1,
		"parts_total": 1,
		"phase":       "completed",
		"status":      "completed",
	})
	writeJSON(w, http.StatusCreated, map[string]any{"node_id": nodeID, "deduped": deduped})
}
