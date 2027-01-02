package tg

import (
	"bytes"
	"context"
	"database/sql"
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
	t.vaultMu.Lock()
	t.vaultKeyFn = fn
	t.vaultMu.Unlock()
}

// WipeVaultMemory zeroes all in-RAM Vault thumbnail buffers, pending queues, and pack state.
func (t *ThumbSyncer) WipeVaultMemory() {
	if t == nil {
		return
	}
	t.vaultMu.Lock()
	defer t.vaultMu.Unlock()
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

// SyncVaultThumbnailWithEpoch drops the thumbnail immediately if the Vault locked or rotated epochs.
func (t *ThumbSyncer) SyncVaultThumbnailWithEpoch(ctx context.Context, startEpoch uint64, nodeID string, thumb []byte) {
	if t == nil || len(thumb) == 0 || nodeID == "" || t.blobStore == nil || t.vaultDB == nil {
		clear(thumb)
		return
	}
	t.vaultMu.Lock()
	if t.stopped.Load() || (t.vaultEpochFn != nil && t.vaultEpochFn() != startEpoch) {
		t.vaultMu.Unlock()
		clear(thumb)
		return
	}
	t.vaultMu.Unlock()
	t.syncVaultThumbnail(ctx, nodeID, thumb)
}

func (t *ThumbSyncer) syncVaultThumbnail(ctx context.Context, nodeID string, thumb []byte) {
	if t == nil || t.stopped.Load() || len(thumb) == 0 || nodeID == "" || t.blobStore == nil || t.vaultDB == nil {
		clear(thumb)
		return
	}
	t.vaultMu.Lock()
	if t.stopped.Load() {
		t.vaultMu.Unlock()
		clear(thumb)
		return
	}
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
		t.vaultMu.Unlock()
		_ = t.FlushVaultNow(ctx)
		return
	}
	if t.vaultFlushTimer != nil {
		t.vaultFlushTimer.Stop()
	}
	t.vaultFlushTimer = time.AfterFunc(thumbBatchFlushDelay, func() {
		if t.stopped.Load() {
			return
		}
		fCtx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		_ = t.FlushVaultNow(fCtx)
	})
	t.vaultMu.Unlock()
}

// FlushVaultNow encrypts and uploads any pending RAM-only Vault thumbnails to #Vault-Thumbnails.
// Performs Telegram network I/O outside vaultMu so WipeVaultMemory never blocks.
func (t *ThumbSyncer) FlushVaultNow(ctx context.Context) error {
	if t == nil || t.stopped.Load() || t.blobStore == nil || t.vaultDB == nil {
		return nil
	}
	t.vaultPackOpMu.Lock()
	defer t.vaultPackOpMu.Unlock()
	t.vaultMu.Lock()
	if t.vaultFlushTimer != nil {
		t.vaultFlushTimer.Stop()
		t.vaultFlushTimer = nil
	}
	if len(t.vaultPending) == 0 || t.vaultKeyFn == nil {
		t.vaultMu.Unlock()
		return nil
	}
	var startEpoch uint64
	if t.vaultEpochFn != nil {
		startEpoch = t.vaultEpochFn()
	}
	keyFn := t.vaultKeyFn
	batch := t.vaultPending
	t.vaultPending = nil
	t.vaultPendingBytes = 0
	prevPack := t.vaultPack
	prevPlainCopy := append([]byte(nil), prevPack.plainBytes...)
	prevEntriesCopy := append([]thumbs.ActivePackEntry(nil), prevPack.entries...)
	t.vaultMu.Unlock()

	requeued := false
	defer func() {
		if !requeued {
			for i := range batch {
				clear(batch[i].Thumb)
			}
		}
		clear(prevPlainCopy)
	}()

	isEpochStale := func() bool {
		if t.stopped.Load() {
			return true
		}
		return t.vaultEpochFn != nil && t.vaultEpochFn() != startEpoch
	}

	db, err := t.vaultDB.DB()
	if err != nil || db == nil || isEpochStale() {
		return nil
	}
	mk, err := keyFn()
	if err != nil || len(mk) != crypto.VaultKeySize {
		return nil
	}
	defer clear(mk)

	chID := t.blobStore.metaInt(ctx, MetaStorageChannelID)
	topicID := t.blobStore.metaInt(ctx, MetaTopicVaultThumbsID)
	if chID <= 0 {
		t.vaultMu.Lock()
		if !isEpochStale() {
			for _, it := range batch {
				t.vaultPendingBytes += len(it.Thumb)
			}
			t.vaultPending = append(batch, t.vaultPending...)
			requeued = true
		}
		t.vaultMu.Unlock()
		return nil
	}
	if prevPack.blobID == "" {
		if hp, ok := t.fetchHydratedVaultPack(ctx, db, mk); ok {
			prevPack = hp
			prevPlainCopy = hp.plainBytes
			prevEntriesCopy = append([]thumbs.ActivePackEntry(nil), hp.entries...)
		}
	}
	if isEpochStale() {
		return nil
	}

	// Compact superseded NodeIDs while rebuilding plainBuf so Vault packs never accumulate dead bytes.
	merged := make(map[string][]byte, len(prevEntriesCopy)+len(batch))
	order := make([]string, 0, len(prevEntriesCopy)+len(batch))
	totalPrev := int64(len(prevPlainCopy))
	for _, e := range prevEntriesCopy {
		if e.Offset < 0 || e.Size < 0 || e.Offset > totalPrev || e.Size > totalPrev-e.Offset {
			continue
		}
		if _, ok := merged[e.NodeID]; !ok {
			order = append(order, e.NodeID)
		}
		merged[e.NodeID] = prevPlainCopy[e.Offset : e.Offset+e.Size]
	}
	for _, item := range batch {
		if len(item.Thumb) == 0 || item.NodeID == "" {
			continue
		}
		if _, ok := merged[item.NodeID]; !ok {
			order = append(order, item.NodeID)
		}
		merged[item.NodeID] = item.Thumb
	}
	var plainBuf bytes.Buffer
	entries := make([]thumbs.ActivePackEntry, 0, len(order))
	for _, nid := range order {
		tb := merged[nid]
		if len(tb) == 0 {
			continue
		}
		entries = append(entries, thumbs.ActivePackEntry{NodeID: nid, Offset: int64(plainBuf.Len()), Size: int64(len(tb))})
		plainBuf.Write(tb)
	}
	plainPack := plainBuf.Bytes()
	if len(plainPack) == 0 || len(entries) == 0 {
		clear(plainPack)
		return nil
	}
	newPack, err := t.uploadAndCommitVaultPack(ctx, db, mk, chID, topicID, prevPack.blobID, prevPack.msgID, plainPack, entries, isEpochStale)
	if err != nil {
		clear(plainPack)
		if !isEpochStale() {
			t.vaultMu.Lock()
			if !isEpochStale() {
				for _, it := range batch {
					t.vaultPendingBytes += len(it.Thumb)
				}
				t.vaultPending = append(batch, t.vaultPending...)
				requeued = true
			}
			t.vaultMu.Unlock()
		}
		log.Printf("aerodrive: vault thumbs flush: %v", err)
		return err
	}
	t.vaultMu.Lock()
	if isEpochStale() {
		clear(newPack.plainBytes)
		t.vaultMu.Unlock()
		return nil
	}
	clear(t.vaultPack.plainBytes)
	t.vaultPack = newPack
	t.vaultMu.Unlock()
	return nil
}

func (t *ThumbSyncer) fetchHydratedVaultPack(ctx context.Context, db *sql.DB, mk []byte) (vaultActivePack, bool) {
	var blobID string
	var chID, msgID, sizeBytes int64
	if err := db.QueryRowContext(ctx, `
SELECT id, channel_id, message_id, size_bytes FROM blobs
WHERE kind = 'vault_thumb_pack' AND size_bytes > 0 AND size_bytes < ? AND ref_count < ?
ORDER BY created_at DESC LIMIT 1`, thumbs.ActivePackMaxBytes, thumbs.ActivePackMaxItems).Scan(&blobID, &chID, &msgID, &sizeBytes); err != nil || blobID == "" || msgID <= 0 {
		return vaultActivePack{}, false
	}
	rows, qErr := db.QueryContext(ctx, `
SELECT id, thumb_offset, thumb_size FROM nodes
WHERE thumb_blob_id = ? AND thumb_size > 0 ORDER BY thumb_offset ASC`, blobID)
	if qErr != nil {
		return vaultActivePack{}, false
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
		return vaultActivePack{}, false
	}
	plain, dErr := crypto.DecryptRange(ctx, func(cCtx context.Context, cOff, cLen int64) ([]byte, error) {
		return t.blobStore.FetchBlobRange(cCtx, blobID, cOff, cLen)
	}, mk, 0, plainTotal)
	if dErr != nil || len(plain) == 0 {
		return vaultActivePack{}, false
	}
	return vaultActivePack{blobID: blobID, msgID: msgID, plainBytes: plain, entries: entries}, true
}
