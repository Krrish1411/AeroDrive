package tg

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"io"
	"log"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/thumbs"
)

type vaultActivePack struct {
	blobID     string
	msgID      int64
	plainBytes []byte
	entries    []thumbs.ActivePackEntry
}

// SetVaultKeyFn configures the volatile Vault master-key provider for encrypted thumbnail sync.
func (t *ThumbSyncer) SetVaultKeyFn(fn func() ([]byte, error)) {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.vaultKeyFn = fn
	t.mu.Unlock()
}

// WipeVaultMemory zeroes all in-RAM Vault thumbnail buffers, pending queues, and pack state.
func (t *ThumbSyncer) WipeVaultMemory() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.vaultFlushTimer != nil {
		t.vaultFlushTimer.Stop()
		t.vaultFlushTimer = nil
	}
	for i := range t.vaultPending {
		clear(t.vaultPending[i].Thumb)
	}
	clear(t.vaultPack.plainBytes)
	t.vaultPending = nil
	t.vaultPendingBytes = 0
	t.vaultPack = vaultActivePack{}
}

func (t *ThumbSyncer) syncVaultThumbnail(ctx context.Context, nodeID string, thumb []byte) {
	if t == nil || len(thumb) == 0 || nodeID == "" || t.blobStore == nil || t.vaultDB == nil {
		return
	}
	t.mu.Lock()
	cp := make([]byte, len(thumb))
	copy(cp, thumb)
	t.vaultPending = append(t.vaultPending, thumbs.ActivePackItem{NodeID: nodeID, Thumb: cp})
	t.vaultPendingBytes += len(cp)
	shouldFlushNow := len(t.vaultPending) >= thumbBatchMaxPending || t.vaultPendingBytes >= thumbBatchMaxBytes
	if shouldFlushNow {
		if t.vaultFlushTimer != nil {
			t.vaultFlushTimer.Stop()
			t.vaultFlushTimer = nil
		}
		t.flushVaultLocked(ctx)
		t.mu.Unlock()
		return
	}
	if t.vaultFlushTimer != nil {
		t.vaultFlushTimer.Stop()
	}
	t.vaultFlushTimer = time.AfterFunc(thumbBatchFlushDelay, func() {
		fCtx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		_ = t.FlushVaultNow(fCtx)
	})
	t.mu.Unlock()
}

// FlushVaultNow encrypts and uploads any pending RAM-only Vault thumbnails to #Vault-Thumbnails.
func (t *ThumbSyncer) FlushVaultNow(ctx context.Context) error {
	if t == nil || t.blobStore == nil || t.vaultDB == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.vaultFlushTimer != nil {
		t.vaultFlushTimer.Stop()
		t.vaultFlushTimer = nil
	}
	if len(t.vaultPending) == 0 {
		return nil
	}
	t.flushVaultLocked(ctx)
	return nil
}

func (t *ThumbSyncer) flushVaultLocked(ctx context.Context) {
	if t.vaultKeyFn == nil || t.vaultDB == nil || len(t.vaultPending) == 0 {
		return
	}
	db, err := t.vaultDB.DB()
	if err != nil || db == nil {
		return
	}
	mk, err := t.vaultKeyFn()
	if err != nil || len(mk) != crypto.VaultKeySize {
		return
	}
	defer clear(mk)

	chID := t.blobStore.metaInt(ctx, MetaStorageChannelID)
	topicID := t.blobStore.metaInt(ctx, MetaTopicVaultThumbsID)
	if chID <= 0 {
		return
	}
	if t.vaultPack.blobID == "" {
		t.tryHydrateVaultPackLocked(ctx, db, mk)
	}
	prevBlobID, prevMsgID := t.vaultPack.blobID, t.vaultPack.msgID

	var plainBuf bytes.Buffer
	plainBuf.Write(t.vaultPack.plainBytes)
	entries := append([]thumbs.ActivePackEntry(nil), t.vaultPack.entries...)
	for _, item := range t.vaultPending {
		if len(item.Thumb) == 0 || item.NodeID == "" {
			continue
		}
		ent := thumbs.ActivePackEntry{NodeID: item.NodeID, Offset: int64(plainBuf.Len()), Size: int64(len(item.Thumb))}
		plainBuf.Write(item.Thumb)
		replaced := false
		for i := range entries {
			if entries[i].NodeID == item.NodeID {
				entries[i] = ent
				replaced = true
				break
			}
		}
		if !replaced {
			entries = append(entries, ent)
		}
	}
	plainPack := plainBuf.Bytes()
	if len(plainPack) == 0 || len(entries) == 0 {
		t.clearVaultPendingLocked()
		return
	}
	if err := t.uploadAndCommitVaultPackLocked(ctx, db, mk, chID, topicID, prevBlobID, prevMsgID, plainPack, entries); err != nil {
		clear(plainPack)
		log.Printf("aerodrive: vault thumbs flush: %v", err)
		return
	}
	t.clearVaultPendingLocked()
}

func (t *ThumbSyncer) clearVaultPendingLocked() {
	for i := range t.vaultPending {
		clear(t.vaultPending[i].Thumb)
	}
	t.vaultPending = nil
	t.vaultPendingBytes = 0
}

func (t *ThumbSyncer) tryHydrateVaultPackLocked(ctx context.Context, db *sql.DB, mk []byte) {
	var blobID string
	var chID, msgID, sizeBytes int64
	if err := db.QueryRowContext(ctx, `
SELECT id, channel_id, message_id, size_bytes FROM blobs
WHERE kind = 'vault_thumb_pack' AND size_bytes > 0 AND size_bytes < ? AND ref_count < ?
ORDER BY created_at DESC LIMIT 1`, thumbs.ActivePackMaxBytes, thumbs.ActivePackMaxItems).Scan(&blobID, &chID, &msgID, &sizeBytes); err != nil || blobID == "" || msgID <= 0 {
		return
	}
	rows, qErr := db.QueryContext(ctx, `
SELECT id, thumb_offset, thumb_size FROM nodes
WHERE thumb_blob_id = ? AND thumb_size > 0 ORDER BY thumb_offset ASC`, blobID)
	if qErr != nil {
		return
	}
	defer func() { _ = rows.Close() }()
	var entries []thumbs.ActivePackEntry
	var plainTotal int64
	for rows.Next() {
		var e thumbs.ActivePackEntry
		if rows.Scan(&e.NodeID, &e.Offset, &e.Size) == nil {
			entries = append(entries, e)
			if end := e.Offset + e.Size; end > plainTotal {
				plainTotal = end
			}
		}
	}
	if plainTotal <= 0 || len(entries) >= thumbs.ActivePackMaxItems {
		return
	}
	plain, dErr := crypto.DecryptRange(ctx, func(cCtx context.Context, cOff, cLen int64) ([]byte, error) {
		return t.blobStore.FetchBlobRange(cCtx, blobID, cOff, cLen)
	}, mk, 0, plainTotal)
	if dErr != nil || len(plain) == 0 {
		return
	}
	t.vaultPack = vaultActivePack{blobID: blobID, msgID: msgID, plainBytes: plain, entries: entries}
}

func (t *ThumbSyncer) uploadAndCommitVaultPackLocked(
	ctx context.Context, db *sql.DB, mk []byte,
	chID, fallbackTopicID int64, prevBlobID string, prevMsgID int64,
	plainPack []byte, entries []thumbs.ActivePackEntry,
) error {
	framedPlain := thumbs.AppendPackFooter(plainPack, entries)
	defer clear(framedPlain)
	encReader, err := crypto.NewADVCEncryptReader(bytes.NewReader(framedPlain), mk)
	if err != nil {
		return err
	}
	encBytes, err := io.ReadAll(encReader)
	if err != nil {
		return err
	}
	defer clear(encBytes)

	upCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	upCtx = WithUploadMeta(upCtx, "thumb_pack_vault.atp.vault", "application/octet-stream")
	_, newChID, topicID, newMsgID, err := t.blobStore.CommitVolume(upCtx, "vault_thumb_pack", bytes.NewReader(encBytes))
	if err != nil {
		return err
	}
	if topicID == 0 {
		topicID = fallbackTopicID
	}
	newBlobID := fmt.Sprintf("%d:%d", newChID, newMsgID)
	tx, err := db.BeginTx(upCtx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now().Unix()
	if _, err := tx.ExecContext(upCtx, `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, blake3_hash, ref_count, dead_bytes, is_encrypted, created_at)
VALUES (?, 'vault_thumb_pack', ?, ?, ?, ?, NULL, ?, 0, 1, ?)`,
		newBlobID, newChID, topicID, newMsgID, int64(len(encBytes)), int64(len(entries)), now); err != nil {
		return err
	}
	for _, e := range entries {
		if _, err := tx.ExecContext(upCtx, `UPDATE nodes SET thumb_blob_id = ?, thumb_offset = ?, thumb_size = ?, updated_at = MAX(COALESCE(updated_at, 0) + 1, ?) WHERE id = ?`, newBlobID, e.Offset, e.Size, now, e.NodeID); err != nil {
			return err
		}
	}
	if prevBlobID != "" && prevBlobID != newBlobID {
		if _, err := tx.ExecContext(upCtx, `UPDATE nodes SET thumb_blob_id = ?, updated_at = MAX(COALESCE(updated_at, 0) + 1, ?) WHERE thumb_blob_id = ?`, newBlobID, now, prevBlobID); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	frozen := len(entries) >= thumbs.ActivePackMaxItems || len(plainPack) >= thumbs.ActivePackMaxBytes
	if frozen {
		clear(t.vaultPack.plainBytes)
		clear(plainPack)
		t.vaultPack = vaultActivePack{}
	} else {
		clear(t.vaultPack.plainBytes)
		t.vaultPack = vaultActivePack{blobID: newBlobID, msgID: newMsgID, plainBytes: plainPack, entries: entries}
	}
	if prevMsgID > 0 {
		delCh := newChID
		if delCh == 0 {
			delCh = chID
		}
		if delErr := t.blobStore.DeleteMessages(upCtx, delCh, []int{int(prevMsgID)}); delErr != nil && t.enqueueDelete != nil {
			t.enqueueDelete(delCh, prevMsgID)
		}
		if prevBlobID != "" && prevBlobID != newBlobID {
			_, _ = db.ExecContext(upCtx, `DELETE FROM blobs WHERE id = ?`, prevBlobID)
		}
	}
	t.cleanupOrphanThumbPacks(upCtx, db, "vault_thumb_pack", newChID)
	if t.cloudSync != nil {
		t.cloudSync.MarkDirty("vault")
	}
	return nil
}
