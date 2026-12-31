package tg

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"log"
	"sync"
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

// ThumbSyncer serializes and batches rolling .atp thumbnail pack uploads to #Thumbnails
// and updates node thumb_blob_id/thumb_offset/thumb_size pointers atomically.
type ThumbSyncer struct {
	mu           sync.Mutex
	blobStore    *GotdBlobStore
	normalDB     *vfs.NormalDB
	vaultDB      *vfs.VaultDB
	packMgr      *thumbs.ActivePackManager
	cloudSync    *syncer.CloudSync
	pendingCount int
	pendingBytes int
	flushTimer   *time.Timer
	baseCtx      context.Context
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

// SyncThumbnail stages thumb into the active rolling pack and debounces upload to #Thumbnails
// (flushing after 3s idle, 20 pending entries, or 256 KB buffered delta).
func (t *ThumbSyncer) SyncThumbnail(ctx context.Context, drive, nodeID string, thumb []byte) {
	if t == nil || len(thumb) == 0 || t.blobStore == nil || t.packMgr == nil || t.normalDB == nil {
		return
	}
	// Security rule (Finding #1): NEVER upload Vault thumbnails to Telegram.
	// Vault previews remain strictly in volatile RAM cache and are wiped on lock.
	if drive == "vault" {
		return
	}

	t.mu.Lock()
	if t.baseCtx == nil {
		t.baseCtx = context.Background()
	}
	db := t.normalDB.DB()
	kind := "thumb_pack"
	if t.packMgr.CurrentBlobID(drive) == "" {
		t.tryHydrateActivePack(ctx, db, drive, kind)
	}
	if _, _, _, _, err := t.packMgr.StageAppend(drive, nodeID, thumb); err != nil {
		t.mu.Unlock()
		log.Printf("aerodrive: thumbs append (%s/%s): %v", drive, nodeID, err)
		return
	}
	t.pendingCount++
	t.pendingBytes += len(thumb)
	shouldFlushNow := t.pendingCount >= thumbBatchMaxPending || t.pendingBytes >= thumbBatchMaxBytes
	if shouldFlushNow {
		if t.flushTimer != nil {
			t.flushTimer.Stop()
			t.flushTimer = nil
		}
		t.flushLocked(ctx, drive)
		t.mu.Unlock()
		return
	}
	if t.flushTimer != nil {
		t.flushTimer.Stop()
	}
	t.flushTimer = time.AfterFunc(thumbBatchFlushDelay, func() {
		fCtx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		_ = t.FlushNow(fCtx)
	})
	t.mu.Unlock()
}

// FlushNow immediately uploads any pending Normal Drive thumbnail pack entries.
func (t *ThumbSyncer) FlushNow(ctx context.Context) error {
	if t == nil || t.blobStore == nil || t.packMgr == nil || t.normalDB == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.flushTimer != nil {
		t.flushTimer.Stop()
		t.flushTimer = nil
	}
	if t.pendingCount == 0 {
		return nil
	}
	t.flushLocked(ctx, "normal")
	return nil
}

func (t *ThumbSyncer) flushLocked(ctx context.Context, drive string) {
	if drive == "vault" || t.pendingCount == 0 {
		return
	}
	db := t.normalDB.DB()
	isEnc := 0
	fileName := "thumb_pack_normal.atp"
	kind := "thumb_pack"

	channelID := t.blobStore.metaInt(ctx, MetaStorageChannelID)
	thumbsTopicID := t.blobStore.metaInt(ctx, MetaTopicThumbsID)
	if channelID <= 0 {
		return
	}
	prevBlobID := t.packMgr.CurrentBlobID(drive)
	packData, prevMsgID, frozen, entries, err := t.packMgr.StageAppend(drive, "", nil)
	if err != nil {
		log.Printf("aerodrive: thumbs stage flush (%s): %v", drive, err)
		return
	}
	if len(packData) == 0 || len(entries) == 0 {
		t.pendingCount = 0
		t.pendingBytes = 0
		return
	}

	upCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	upCtx = WithUploadMeta(upCtx, fileName, "application/octet-stream")
	_, chID, topicID, newMsgID, err := t.blobStore.CommitVolume(upCtx, kind, bytes.NewReader(packData))
	if err != nil {
		log.Printf("aerodrive: thumbs upload (%s): %v", drive, err)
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
		newBlobID, kind, chID, topicID, newMsgID, int64(len(packData)), int64(len(entries)), isEnc, now); err != nil {
		log.Printf("aerodrive: thumbs insert blob: %v", err)
		return
	}
	for _, e := range entries {
		if _, err := tx.ExecContext(ctx, `
UPDATE nodes SET thumb_blob_id = ?, thumb_offset = ?, thumb_size = ? WHERE id = ?`,
			newBlobID, e.Offset, e.Size, e.NodeID); err != nil {
			log.Printf("aerodrive: thumbs update node %s: %v", e.NodeID, err)
			return
		}
	}
	if err := tx.Commit(); err != nil {
		log.Printf("aerodrive: thumbs commit tx: %v", err)
		return
	}

	_ = t.packMgr.CommitUploaded(drive, newBlobID, newMsgID, packData, entries, frozen)
	t.pendingCount = 0
	t.pendingBytes = 0
	if prevMsgID > 0 {
		_ = t.blobStore.DeleteMessages(upCtx, chID, []int{int(prevMsgID)})
		if prevBlobID != "" && prevBlobID != newBlobID {
			_, _ = db.ExecContext(ctx, `DELETE FROM blobs WHERE id = ?`, prevBlobID)
		}
	}
	t.cleanupOrphanThumbPacks(upCtx, db, kind, chID)
	if t.cloudSync != nil {
		t.cloudSync.MarkDirty(drive)
	}
}

func (t *ThumbSyncer) tryHydrateActivePack(ctx context.Context, db *sql.DB, drive, kind string) {
	var blobID string
	var chID, msgID, sizeBytes int64
	err := db.QueryRowContext(ctx, `
SELECT id, channel_id, message_id, size_bytes FROM blobs
WHERE kind = ? AND size_bytes > 0 AND size_bytes < ?
ORDER BY created_at DESC LIMIT 1`, kind, thumbs.ActivePackMaxBytes).Scan(&blobID, &chID, &msgID, &sizeBytes)
	if err != nil || blobID == "" || chID <= 0 || msgID <= 0 {
		return
	}
	packBytes, rErr := t.blobStore.FetchBlobRange(ctx, blobID, 0, sizeBytes)
	if rErr != nil || len(packBytes) == 0 {
		return
	}
	rows, qErr := db.QueryContext(ctx, `
SELECT id, thumb_offset, thumb_size FROM nodes
WHERE thumb_blob_id = ? AND thumb_size > 0
ORDER BY thumb_offset ASC`, blobID)
	if qErr != nil {
		return
	}
	defer func() { _ = rows.Close() }()
	var entries []thumbs.ActivePackEntry
	for rows.Next() {
		var e thumbs.ActivePackEntry
		if rows.Scan(&e.NodeID, &e.Offset, &e.Size) == nil {
			entries = append(entries, e)
		}
	}
	_ = t.packMgr.Hydrate(drive, blobID, msgID, packBytes, entries)
}

func (t *ThumbSyncer) cleanupOrphanThumbPacks(ctx context.Context, db *sql.DB, kind string, chID int64) {
	rows, err := db.QueryContext(ctx, `
SELECT id, message_id FROM blobs b
WHERE b.kind = ? AND NOT EXISTS (SELECT 1 FROM nodes n WHERE n.thumb_blob_id = b.id)`, kind)
	if err != nil {
		return
	}
	defer func() { _ = rows.Close() }()
	var delIDs []string
	var delMsgs []int
	for rows.Next() {
		var id string
		var msgID int64
		if rows.Scan(&id, &msgID) == nil {
			delIDs = append(delIDs, id)
			if msgID > 0 {
				delMsgs = append(delMsgs, int(msgID))
			}
		}
	}
	if len(delMsgs) > 0 {
		_ = t.blobStore.DeleteMessages(ctx, chID, delMsgs)
	}
	for _, id := range delIDs {
		_, _ = db.ExecContext(ctx, `DELETE FROM blobs WHERE id = ?`, id)
	}
}
