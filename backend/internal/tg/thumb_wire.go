package tg

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/syncer"
	"github.com/krrish1411/aerodrive/backend/internal/thumbs"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

const (
	thumbBatchFlushDelay = 3 * time.Second
	thumbBatchMaxPending = 20
	thumbBatchMaxBytes   = 256 * 1024
)

// ThumbSyncer batches rolling .atp thumbnail pack uploads to #Thumbnails.
// Normal and Vault use separate mutexes and run Telegram network I/O unlocked so
// WipeVaultMemory never blocks on a slow upload.
type ThumbSyncer struct {
	normalMu          sync.Mutex
	normalPackOpMu    sync.Mutex
	vaultMu           sync.Mutex
	vaultPackOpMu     sync.Mutex
	stopped           atomic.Bool
	blobStore         *GotdBlobStore
	normalDB          *vfs.NormalDB
	vaultDB           *vfs.VaultDB
	packMgr           *thumbs.ActivePackManager
	cloudSync         *syncer.CloudSync
	pending           []thumbs.ActivePackItem
	pendingBytes      int
	flushTimer        *time.Timer
	vaultKeyFn        func() ([]byte, error)
	vaultEpochFn      func() uint64
	vaultPending      []thumbs.ActivePackItem
	vaultPendingBytes int
	vaultFlushTimer   *time.Timer
	vaultPack         vaultActivePack
	enqueueDelete     func(chID, msgID int64)
	onDeleteFailed    func(chID int64, msgIDs []int)
	onPackInvalidated func(blobID string)
}

// SetPackInvalidateFn registers a callback invoked whenever a Normal thumb pack is pruned/replaced.
func (t *ThumbSyncer) SetPackInvalidateFn(fn func(blobID string)) {
	t.normalMu.Lock()
	t.onPackInvalidated = fn
	t.normalMu.Unlock()
}

// NewThumbSyncer constructs a rolling thumbnail pack syncer.
func NewThumbSyncer(
	blobStore *GotdBlobStore,
	normalDB *vfs.NormalDB,
	vaultDB *vfs.VaultDB,
	packMgr *thumbs.ActivePackManager,
	cloudSync *syncer.CloudSync,
) *ThumbSyncer {
	return &ThumbSyncer{
		blobStore: blobStore,
		normalDB:  normalDB,
		vaultDB:   vaultDB,
		packMgr:   packMgr,
		cloudSync: cloudSync,
	}
}

// SyncThumbnail stages thumb into the active rolling pack and debounces upload to #Thumbnails.
func (t *ThumbSyncer) SyncThumbnail(ctx context.Context, drive, nodeID string, thumb []byte) {
	if t == nil || t.stopped.Load() || len(thumb) == 0 || t.blobStore == nil || t.packMgr == nil || t.normalDB == nil {
		return
	}
	if drive == "vault" {
		t.syncVaultThumbnail(ctx, nodeID, thumb)
		return
	}

	t.normalMu.Lock()
	if t.stopped.Load() {
		t.normalMu.Unlock()
		return
	}
	cp := make([]byte, len(thumb))
	copy(cp, thumb)
	t.pending = append(t.pending, thumbs.ActivePackItem{NodeID: nodeID, Thumb: cp})
	t.pendingBytes += len(cp)
	shouldFlushNow := len(t.pending) >= thumbBatchMaxPending || t.pendingBytes >= thumbBatchMaxBytes
	if shouldFlushNow {
		if t.flushTimer != nil {
			t.flushTimer.Stop()
			t.flushTimer = nil
		}
		t.normalMu.Unlock()
		t.flushNormal(ctx)
		return
	}
	if t.flushTimer != nil {
		t.flushTimer.Stop()
	}
	t.flushTimer = time.AfterFunc(thumbBatchFlushDelay, func() {
		if t.stopped.Load() {
			return
		}
		fCtx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		t.flushNormal(fCtx)
	})
	t.normalMu.Unlock()
}

// FlushNow immediately uploads any pending Normal (and Vault if unlocked) thumbnail pack entries.
func (t *ThumbSyncer) FlushNow(ctx context.Context) error {
	if t == nil || t.stopped.Load() || t.blobStore == nil || t.packMgr == nil || t.normalDB == nil {
		return nil
	}
	t.normalMu.Lock()
	if t.flushTimer != nil {
		t.flushTimer.Stop()
		t.flushTimer = nil
	}
	hasNormal := len(t.pending) > 0
	t.normalMu.Unlock()
	if hasNormal {
		t.flushNormal(ctx)
	}
	_ = t.FlushVaultNow(ctx)
	return nil
}

func (t *ThumbSyncer) flushNormal(ctx context.Context) {
	if t.stopped.Load() {
		return
	}
	t.normalPackOpMu.Lock()
	defer t.normalPackOpMu.Unlock()
	t.normalMu.Lock()
	if len(t.pending) == 0 {
		t.normalMu.Unlock()
		return
	}
	batch := make([]thumbs.ActivePackItem, len(t.pending))
	copy(batch, t.pending)
	t.pending = nil
	t.pendingBytes = 0
	t.normalMu.Unlock()

	db := t.normalDB.DB()
	const (
		drive    = "normal"
		isEnc    = 0
		fileName = "thumb_pack_normal.atp"
		kind     = "thumb_pack"
	)
	channelID := t.blobStore.metaInt(ctx, MetaStorageChannelID)
	thumbsTopicID := t.blobStore.metaInt(ctx, MetaTopicThumbsID)
	if channelID <= 0 {
		t.requeueNormal(batch)
		return
	}
	if t.packMgr.CurrentBlobID(drive) == "" {
		t.tryHydrateActivePack(ctx, db, drive, kind)
	}
	prevBlobID := t.packMgr.CurrentBlobID(drive)
	expectedGen := t.packMgr.CurrentGeneration(drive)
	packData, prevMsgID, frozen, entries, err := t.packMgr.StageAppendBatch(drive, batch)
	if err != nil {
		log.Printf("aerodrive: thumbs stage flush (%s): %v", drive, err)
		t.requeueNormal(batch)
		return
	}
	if len(packData) == 0 || len(entries) == 0 {
		return
	}

	uploadBytes := thumbs.AppendPackFooter(packData, entries)
	upCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	upCtx = WithUploadMeta(upCtx, fileName, "application/octet-stream")
	_, chID, topicID, newMsgID, err := t.blobStore.CommitVolume(upCtx, kind, bytes.NewReader(uploadBytes))
	if err != nil {
		log.Printf("aerodrive: thumbs upload (%s): %v", drive, err)
		t.requeueNormal(batch)
		return
	}
	committed := false
	defer func() {
		if !committed && newMsgID > 0 {
			t.recordDeleteFailure(chID, []int{int(newMsgID)})
		}
	}()
	if t.stopped.Load() {
		return
	}
	if topicID == 0 {
		topicID = thumbsTopicID
	}

	newBlobID := fmt.Sprintf("%d:%d", chID, newMsgID)
	now := time.Now().Unix()

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		log.Printf("aerodrive: thumbs begin tx: %v", err)
		return
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, blake3_hash, ref_count, dead_bytes, is_encrypted, created_at)
VALUES (?, ?, ?, ?, ?, ?, NULL, ?, 0, ?, ?)`,
		newBlobID, kind, chID, topicID, newMsgID, int64(len(uploadBytes)), int64(len(entries)), isEnc, now); err != nil {
		log.Printf("aerodrive: thumbs insert blob: %v", err)
		return
	}
	for _, e := range entries {
		if _, err := tx.ExecContext(ctx, `
UPDATE nodes SET thumb_blob_id = ?, thumb_offset = ?, thumb_size = ?, updated_at = MAX(COALESCE(updated_at, 0) + 1, ?) WHERE id = ?`,
			newBlobID, e.Offset, e.Size, now, e.NodeID); err != nil {
			log.Printf("aerodrive: thumbs update node %s: %v", e.NodeID, err)
			return
		}
	}
	if prevBlobID != "" && prevBlobID != newBlobID {
		if _, err := tx.ExecContext(ctx, `
UPDATE nodes SET thumb_blob_id = ?, updated_at = MAX(COALESCE(updated_at, 0) + 1, ?)
WHERE thumb_blob_id = ?`, newBlobID, now, prevBlobID); err != nil {
			log.Printf("aerodrive: thumbs migrate copied refs: %v", err)
			return
		}
	}
	if err := tx.Commit(); err != nil {
		log.Printf("aerodrive: thumbs commit tx: %v", err)
		return
	}
	committed = true

	genErr := t.packMgr.CommitUploadedWithGen(drive, newBlobID, newMsgID, packData, entries, frozen, expectedGen)
	if genErr != nil {
		log.Printf("aerodrive: thumbs commit stale pack (%s): %v", drive, genErr)
	} else if prevMsgID > 0 {
		if delErr := t.blobStore.DeleteMessages(upCtx, chID, []int{int(prevMsgID)}); delErr != nil {
			t.recordDeleteFailure(chID, []int{int(prevMsgID)})
		}
		if prevBlobID != "" && prevBlobID != newBlobID {
			_, _ = db.ExecContext(ctx, `DELETE FROM blobs WHERE id = ?`, prevBlobID)
			if t.onPackInvalidated != nil {
				t.onPackInvalidated(prevBlobID)
			}
		}
	}
	t.cleanupOrphanThumbPacks(upCtx, db, kind, chID)
	if t.cloudSync != nil {
		t.cloudSync.MarkDirty(drive)
	}
}

func (t *ThumbSyncer) requeueNormal(batch []thumbs.ActivePackItem) {
	if t.stopped.Load() || len(batch) == 0 {
		return
	}
	t.normalMu.Lock()
	defer t.normalMu.Unlock()
	if t.stopped.Load() {
		return
	}
	for _, it := range batch {
		t.pendingBytes += len(it.Thumb)
	}
	t.pending = append(batch, t.pending...)
}
