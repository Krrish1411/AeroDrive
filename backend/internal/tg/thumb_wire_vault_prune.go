package tg

import (
	"bytes"
	"context"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/thumbs"
)

// pruneVaultThumbnails snapshots Vault state under vaultMu, executes Telegram I/O
// unlocked (with isEpochStale guard), and swaps the updated pack back under vaultMu.
func (t *ThumbSyncer) pruneVaultThumbnails(ctx context.Context, delSet map[string]bool) {
	t.vaultPackOpMu.Lock()
	defer t.vaultPackOpMu.Unlock()
	t.vaultMu.Lock()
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
		t.vaultMu.Unlock()
		return
	}
	var startEpoch uint64
	if t.vaultEpochFn != nil {
		startEpoch = t.vaultEpochFn()
	}
	keyFn := t.vaultKeyFn
	vaultDB := t.vaultDB
	snap := vaultActivePack{
		blobID:     t.vaultPack.blobID,
		msgID:      t.vaultPack.msgID,
		plainBytes: append([]byte(nil), t.vaultPack.plainBytes...),
		entries:    append([]thumbs.ActivePackEntry(nil), t.vaultPack.entries...),
	}
	t.vaultMu.Unlock()
	defer clear(snap.plainBytes)

	isEpochStale := func() bool {
		return t.stopped.Load() || (t.vaultEpochFn != nil && t.vaultEpochFn() != startEpoch)
	}

	db, err := vaultDB.DB()
	if err != nil || db == nil || isEpochStale() {
		return
	}
	mk, err := keyFn()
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
	if snap.blobID == "" {
		if hp, ok := t.fetchHydratedVaultPack(ctx, db, mk); ok {
			clear(snap.plainBytes)
			snap = hp
		}
	}
	if snap.blobID == "" || isEpochStale() {
		return
	}

	var newPlain bytes.Buffer
	var newEntries []thumbs.ActivePackEntry
	removed := false
	totalLen := int64(len(snap.plainBytes))
	for _, e := range snap.entries {
		if delSet[e.NodeID] {
			removed = true
			continue
		}
		if e.Offset < 0 || e.Size < 0 || e.Offset > totalLen || e.Size > totalLen-e.Offset {
			continue
		}
		newEntries = append(newEntries, thumbs.ActivePackEntry{NodeID: e.NodeID, Offset: int64(newPlain.Len()), Size: e.Size})
		newPlain.Write(snap.plainBytes[e.Offset : e.Offset+e.Size])
	}
	if !removed || isEpochStale() {
		return
	}

	prevBlobID, prevMsgID := snap.blobID, snap.msgID
	if len(newEntries) == 0 {
		if prevMsgID > 0 {
			if delErr := t.blobStore.DeleteMessages(ctx, chID, []int{int(prevMsgID)}); delErr != nil {
				t.recordDeleteFailure(chID, []int{int(prevMsgID)})
			}
		}
		_, _ = db.ExecContext(ctx, `DELETE FROM blobs WHERE id = ?`, prevBlobID)
		t.vaultMu.Lock()
		if !isEpochStale() && t.vaultPack.blobID == prevBlobID {
			clear(t.vaultPack.plainBytes)
			t.vaultPack = vaultActivePack{}
		}
		t.vaultMu.Unlock()
		if t.cloudSync != nil {
			t.cloudSync.MarkDirty("vault")
		}
		return
	}
	np, err := t.uploadAndCommitVaultPack(ctx, db, mk, chID, topicID, prevBlobID, prevMsgID, newPlain.Bytes(), newEntries, isEpochStale)
	if err != nil {
		clear(newPlain.Bytes())
		return
	}
	t.vaultMu.Lock()
	if isEpochStale() {
		clear(np.plainBytes)
		t.vaultMu.Unlock()
		return
	}
	clear(t.vaultPack.plainBytes)
	t.vaultPack = np
	t.vaultMu.Unlock()
}
