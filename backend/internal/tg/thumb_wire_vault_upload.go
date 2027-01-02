package tg

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"io"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/thumbs"
)

func (t *ThumbSyncer) uploadAndCommitVaultPack(
	ctx context.Context, db *sql.DB, mk []byte,
	chID, fallbackTopicID int64, prevBlobID string, prevMsgID int64,
	plainPack []byte, entries []thumbs.ActivePackEntry, isEpochStale func() bool,
) (vaultActivePack, error) {
	framedPlain := thumbs.AppendPackFooter(plainPack, entries)
	defer clear(framedPlain)
	encReader, err := crypto.NewADVCEncryptReader(bytes.NewReader(framedPlain), mk)
	if err != nil {
		return vaultActivePack{}, err
	}
	encBytes, err := io.ReadAll(encReader)
	if err != nil {
		return vaultActivePack{}, err
	}
	defer clear(encBytes)

	upCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	upCtx = WithUploadMeta(upCtx, "thumb_pack_vault.atp.vault", "application/octet-stream")
	_, newChID, topicID, newMsgID, err := t.blobStore.CommitVolume(upCtx, "vault_thumb_pack", bytes.NewReader(encBytes))
	if err != nil {
		return vaultActivePack{}, err
	}
	committed := false
	defer func() {
		if !committed && newMsgID > 0 {
			delCh := newChID
			if delCh == 0 {
				delCh = chID
			}
			t.recordDeleteFailure(delCh, []int{int(newMsgID)})
		}
	}()
	if isEpochStale != nil && isEpochStale() {
		clear(plainPack)
		return vaultActivePack{}, crypto.ErrVaultLocked
	}
	if topicID == 0 {
		topicID = fallbackTopicID
	}
	newBlobID := fmt.Sprintf("%d:%d", newChID, newMsgID)
	tx, err := db.BeginTx(upCtx, nil)
	if err != nil {
		return vaultActivePack{}, err
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now().Unix()
	if _, err := tx.ExecContext(upCtx, `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, blake3_hash, ref_count, dead_bytes, is_encrypted, created_at)
VALUES (?, 'vault_thumb_pack', ?, ?, ?, ?, NULL, ?, 0, 1, ?)`,
		newBlobID, newChID, topicID, newMsgID, int64(len(encBytes)), int64(len(entries)), now); err != nil {
		return vaultActivePack{}, err
	}
	for _, e := range entries {
		var oldOff, oldSize int64
		_ = tx.QueryRowContext(upCtx, `SELECT thumb_offset, thumb_size FROM nodes WHERE id = ?`, e.NodeID).Scan(&oldOff, &oldSize)
		if prevBlobID != "" && oldSize > 0 {
			if _, err := tx.ExecContext(upCtx, `
UPDATE nodes SET thumb_blob_id = ?, thumb_offset = ?, thumb_size = ?, updated_at = MAX(COALESCE(updated_at, 0) + 1, ?)
WHERE id = ? OR (thumb_blob_id = ? AND thumb_offset = ? AND thumb_size = ?)`,
				newBlobID, e.Offset, e.Size, now, e.NodeID, prevBlobID, oldOff, oldSize); err != nil {
				return vaultActivePack{}, err
			}
			continue
		}
		if _, err := tx.ExecContext(upCtx, `UPDATE nodes SET thumb_blob_id = ?, thumb_offset = ?, thumb_size = ?, updated_at = MAX(COALESCE(updated_at, 0) + 1, ?) WHERE id = ?`, newBlobID, e.Offset, e.Size, now, e.NodeID); err != nil {
			return vaultActivePack{}, err
		}
	}
	prevRefCountZero := false
	if prevBlobID != "" && prevBlobID != newBlobID {
		var left int
		if err := tx.QueryRowContext(upCtx, `SELECT COUNT(1) FROM nodes WHERE thumb_blob_id = ?`, prevBlobID).Scan(&left); err == nil && left == 0 {
			prevRefCountZero = true
			if _, err := tx.ExecContext(upCtx, `DELETE FROM blobs WHERE id = ?`, prevBlobID); err != nil {
				return vaultActivePack{}, err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return vaultActivePack{}, err
	}
	committed = true
	if prevMsgID > 0 && prevRefCountZero {
		delCh := newChID
		if delCh == 0 {
			delCh = chID
		}
		if delErr := t.blobStore.DeleteMessages(upCtx, delCh, []int{int(prevMsgID)}); delErr != nil {
			t.recordDeleteFailure(delCh, []int{int(prevMsgID)})
		}
		if prevBlobID != "" && prevBlobID != newBlobID {
			_, _ = db.ExecContext(upCtx, `DELETE FROM blobs WHERE id = ?`, prevBlobID)
		}
	}
	t.cleanupOrphanThumbPacks(upCtx, db, "vault_thumb_pack", newChID)
	if t.cloudSync != nil {
		t.cloudSync.MarkDirty("vault")
	}
	if len(entries) >= thumbs.ActivePackMaxItems || len(plainPack) >= thumbs.ActivePackMaxBytes {
		clear(plainPack)
		return vaultActivePack{}, nil
	}
	return vaultActivePack{blobID: newBlobID, msgID: newMsgID, plainBytes: plainPack, entries: entries}, nil
}
