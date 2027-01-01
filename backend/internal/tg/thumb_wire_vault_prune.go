package tg

import (
	"bytes"
	"context"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/thumbs"
)

func (t *ThumbSyncer) pruneVaultThumbnailsLocked(ctx context.Context, delSet map[string]bool) {
	if len(t.vaultPending) > 0 {
		kept := make([]thumbs.ActivePackItem, 0, len(t.vaultPending))
		sum := 0
		for _, item := range t.vaultPending {
			if delSet[item.NodeID] {
				clear(item.Thumb)
				continue
			}
			kept = append(kept, item)
			sum += len(item.Thumb)
		}
		t.vaultPending, t.vaultPendingBytes = kept, sum
	}
	if t.vaultKeyFn == nil || t.vaultDB == nil {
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
	t.cleanupOrphanThumbPacks(ctx, db, "vault_thumb_pack", chID)
	if t.vaultPack.blobID == "" {
		if hp, ok := t.fetchHydratedVaultPack(ctx, db, mk); ok {
			t.vaultPack = hp
		}
	}
	if t.vaultPack.blobID == "" {
		return
	}
	var newPlain bytes.Buffer
	var newEntries []thumbs.ActivePackEntry
	removed := false
	totalLen := int64(len(t.vaultPack.plainBytes))
	for _, e := range t.vaultPack.entries {
		if delSet[e.NodeID] {
			removed = true
			continue
		}
		if e.Offset < 0 || e.Size < 0 || e.Offset > totalLen || e.Size > totalLen-e.Offset {
			continue
		}
		end := e.Offset + e.Size
		newEntries = append(newEntries, thumbs.ActivePackEntry{NodeID: e.NodeID, Offset: int64(newPlain.Len()), Size: e.Size})
		newPlain.Write(t.vaultPack.plainBytes[e.Offset:end])
	}
	if !removed {
		return
	}
	prevBlobID, prevMsgID := t.vaultPack.blobID, t.vaultPack.msgID
	if len(newEntries) == 0 {
		if prevMsgID > 0 {
			if delErr := t.blobStore.DeleteMessages(ctx, chID, []int{int(prevMsgID)}); delErr != nil {
				t.recordDeleteFailure(chID, []int{int(prevMsgID)})
			}
		}
		_, _ = db.ExecContext(ctx, `DELETE FROM blobs WHERE id = ?`, prevBlobID)
		clear(t.vaultPack.plainBytes)
		t.vaultPack = vaultActivePack{}
		if t.cloudSync != nil {
			t.cloudSync.MarkDirty("vault")
		}
		return
	}
	if np, err := t.uploadAndCommitVaultPack(ctx, db, mk, chID, topicID, prevBlobID, prevMsgID, newPlain.Bytes(), newEntries, nil); err == nil {
		clear(t.vaultPack.plainBytes)
		t.vaultPack = np
	}
}
