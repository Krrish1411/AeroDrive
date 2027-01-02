package tg

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/thumbs"
)

// PruneDeletedThumbnails removes permanently deleted nodes' thumbnails from pending
// queues and compacts/deletes the active Normal Drive .atp pack in #Thumbnails.
// Performs Telegram network I/O outside both vaultMu and normalMu.
func (t *ThumbSyncer) PruneDeletedThumbnails(ctx context.Context, drive string, deletedNodeIDs []string) {
	if t == nil || len(deletedNodeIDs) == 0 || t.blobStore == nil {
		return
	}
	delSet := make(map[string]bool, len(deletedNodeIDs))
	for _, id := range deletedNodeIDs {
		if id != "" {
			delSet[id] = true
		}
	}
	if len(delSet) == 0 {
		return
	}

	if drive == "vault" {
		t.pruneVaultThumbnails(ctx, delSet)
		return
	}

	t.normalPackOpMu.Lock()
	defer t.normalPackOpMu.Unlock()
	t.normalMu.Lock()
	if t.packMgr == nil || t.normalDB == nil {
		t.normalMu.Unlock()
		return
	}
	if len(t.pending) > 0 {
		keptPending := make([]thumbs.ActivePackItem, 0, len(t.pending))
		bytesSum := 0
		for _, item := range t.pending {
			if delSet[item.NodeID] {
				continue
			}
			keptPending = append(keptPending, item)
			bytesSum += len(item.Thumb)
		}
		t.pending = keptPending
		t.pendingBytes = bytesSum
	}
	packMgr := t.packMgr
	normalDB := t.normalDB
	onPackInv := t.onPackInvalidated
	t.normalMu.Unlock()

	db := normalDB.DB()
	chID := t.blobStore.metaInt(ctx, MetaStorageChannelID)
	thumbsTopicID := t.blobStore.metaInt(ctx, MetaTopicThumbsID)
	if chID <= 0 {
		return
	}

	t.cleanupOrphanThumbPacks(ctx, db, "thumb_pack", chID)

	t.normalMu.Lock()
	prevBlobID := packMgr.CurrentBlobID(drive)
	t.normalMu.Unlock()
	if prevBlobID == "" {
		t.tryHydrateActivePack(ctx, db, drive, "thumb_pack")
		t.normalMu.Lock()
		prevBlobID = packMgr.CurrentBlobID(drive)
		t.normalMu.Unlock()
	}

	t.normalMu.Lock()
	expectedGen := packMgr.CurrentGeneration(drive)
	packData, prevMsgID, entries, changed, empty, err := packMgr.RemoveNodes(drive, delSet)
	t.normalMu.Unlock()
	if err != nil || !changed {
		return
	}

	upCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()

	if empty {
		if prevMsgID > 0 {
			if delErr := t.blobStore.DeleteMessages(upCtx, chID, []int{int(prevMsgID)}); delErr != nil {
				t.recordDeleteFailure(chID, []int{int(prevMsgID)})
			}
		}
		if prevBlobID != "" {
			_, _ = db.ExecContext(upCtx, `DELETE FROM blobs WHERE id = ?`, prevBlobID)
			if onPackInv != nil {
				onPackInv(prevBlobID)
			}
		}
		t.normalMu.Lock()
		packMgr.Reset(drive)
		t.normalMu.Unlock()
		if t.cloudSync != nil {
			t.cloudSync.MarkDirty(drive)
		}
		return
	}

	uploadBytes := thumbs.AppendPackFooter(packData, entries)
	upCtx = WithUploadMeta(upCtx, "thumb_pack_normal.atp", "application/octet-stream")
	_, newChID, topicID, newMsgID, err := t.blobStore.CommitVolume(upCtx, "thumb_pack", bytes.NewReader(uploadBytes))
	if err != nil {
		log.Printf("aerodrive: thumbs prune re-upload (%s): %v", drive, err)
		return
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
	if t.stopped.Load() {
		return
	}
	if topicID == 0 {
		topicID = thumbsTopicID
	}
	newBlobID := fmt.Sprintf("%d:%d", newChID, newMsgID)
	now := time.Now().Unix()

	tx, err := db.BeginTx(upCtx, nil)
	if err != nil {
		return
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(upCtx, `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, blake3_hash, ref_count, dead_bytes, is_encrypted, created_at)
VALUES (?, 'thumb_pack', ?, ?, ?, ?, NULL, ?, 0, 0, ?)`,
		newBlobID, newChID, topicID, newMsgID, int64(len(uploadBytes)), int64(len(entries)), now); err != nil {
		return
	}
	for _, e := range entries {
		var oldOff, oldSize int64
		_ = tx.QueryRowContext(upCtx, `SELECT thumb_offset, thumb_size FROM nodes WHERE id = ?`, e.NodeID).Scan(&oldOff, &oldSize)
		if prevBlobID != "" && oldSize > 0 {
			if _, err := tx.ExecContext(upCtx, `
UPDATE nodes SET thumb_blob_id = ?, thumb_offset = ?, thumb_size = ?, updated_at = MAX(COALESCE(updated_at, 0) + 1, ?)
WHERE id = ? OR (thumb_blob_id = ? AND thumb_offset = ? AND thumb_size = ?)`,
				newBlobID, e.Offset, e.Size, now, e.NodeID, prevBlobID, oldOff, oldSize); err != nil {
				return
			}
			continue
		}
		if _, err := tx.ExecContext(upCtx, `
UPDATE nodes SET thumb_blob_id = ?, thumb_offset = ?, thumb_size = ?, updated_at = MAX(COALESCE(updated_at, 0) + 1, ?) WHERE id = ?`,
			newBlobID, e.Offset, e.Size, now, e.NodeID); err != nil {
			return
		}
	}
	if err := tx.Commit(); err != nil {
		return
	}
	committed = true
	t.normalMu.Lock()
	if cErr := packMgr.CommitUploadedWithGen(drive, newBlobID, newMsgID, packData, entries, false, expectedGen); cErr != nil {
		log.Printf("aerodrive: thumbs prune stale pack (%s): %v", drive, cErr)
	}
	t.normalMu.Unlock()
	if prevMsgID > 0 {
		if delErr := t.blobStore.DeleteMessages(upCtx, newChID, []int{int(prevMsgID)}); delErr != nil {
			t.recordDeleteFailure(newChID, []int{int(prevMsgID)})
		}
		if prevBlobID != "" && prevBlobID != newBlobID {
			if onPackInv != nil {
				onPackInv(prevBlobID)
			}
			var left int
			if db.QueryRowContext(upCtx, `SELECT COUNT(1) FROM nodes WHERE thumb_blob_id = ?`, prevBlobID).Scan(&left) == nil && left == 0 {
				_, _ = db.ExecContext(upCtx, `DELETE FROM blobs WHERE id = ?`, prevBlobID)
			}
		}
	}
	if t.cloudSync != nil {
		t.cloudSync.MarkDirty(drive)
	}
}
