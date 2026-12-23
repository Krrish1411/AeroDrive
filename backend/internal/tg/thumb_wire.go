package tg

import (
	"bytes"
	"context"
	"log"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/krrish1411/aerodrive/backend/internal/syncer"
	"github.com/krrish1411/aerodrive/backend/internal/thumbs"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

// ThumbSyncer serializes rolling .atp/.vatp thumbnail pack uploads to the #Thumbnails topic
// and updates node thumb_blob_id/thumb_offset/thumb_size pointers atomically.
type ThumbSyncer struct {
	mu        sync.Mutex
	blobStore *GotdBlobStore
	normalDB  *vfs.NormalDB
	vaultDB   *vfs.VaultDB
	packMgr   *thumbs.ActivePackManager
	cloudSync *syncer.CloudSync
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

// SyncThumbnail appends thumb to the active rolling pack, uploads it to #Thumbnails,
// atomically updates all node pointers in SQLite, deletes the superseded Telegram message,
// and marks the drive dirty for VFS snapshot sync.
func (t *ThumbSyncer) SyncThumbnail(ctx context.Context, drive, nodeID string, thumb []byte) {
	if t == nil || len(thumb) == 0 || t.blobStore == nil || t.packMgr == nil || t.normalDB == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()

	db := t.normalDB.DB()
	isEnc := 0
	fileName := "thumb_pack_normal.atp"
	kind := "thumb_pack"
	if drive == "vault" {
		if t.vaultDB == nil || !t.vaultDB.IsUnlocked() {
			return
		}
		vDB, vErr := t.vaultDB.DB()
		if vErr != nil || vDB == nil {
			return
		}
		db = vDB
		isEnc = 1
		fileName = "thumb_pack_vault.vatp"
		kind = "thumb_pack_vault"
	}

	channelID := t.blobStore.metaInt(ctx, MetaStorageChannelID)
	thumbsTopicID := t.blobStore.metaInt(ctx, MetaTopicThumbsID)
	if channelID <= 0 {
		return
	}

	prevBlobID := t.packMgr.CurrentBlobID(drive)
	packData, prevMsgID, frozen, _, err := t.packMgr.Append(drive, nodeID, thumb)
	if err != nil {
		log.Printf("aerodrive: thumbs append (%s/%s): %v", drive, nodeID, err)
		return
	}

	upCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	upCtx = WithUploadMeta(upCtx, fileName, "application/octet-stream")
	_, chID, topicID, newMsgID, err := t.blobStore.CommitVolume(upCtx, kind, bytes.NewReader(packData))
	if err != nil {
		log.Printf("aerodrive: thumbs upload (%s/%s): %v", drive, nodeID, err)
		return
	}
	if topicID == 0 {
		topicID = thumbsTopicID
	}

	entries := t.packMgr.CurrentEntries(drive)
	newBlobID := uuid.NewString()
	now := time.Now().Unix()

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		log.Printf("aerodrive: thumbs begin tx: %v", err)
		return
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, blake3_hash, ref_count, dead_bytes, is_encrypted, created_at)
VALUES (?, 'thumb_pack', ?, ?, ?, ?, NULL, ?, 0, ?, ?)`,
		newBlobID, chID, topicID, newMsgID, int64(len(packData)), int64(len(entries)), isEnc, now); err != nil {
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

	_ = t.packMgr.MarkUploaded(drive, newBlobID, newMsgID, frozen)
	if prevMsgID > 0 {
		_ = t.blobStore.DeleteMessages(upCtx, chID, []int{int(prevMsgID)})
		if prevBlobID != "" && prevBlobID != newBlobID {
			_, _ = db.ExecContext(ctx, `DELETE FROM blobs WHERE id = ?`, prevBlobID)
		}
	}
	if t.cloudSync != nil {
		t.cloudSync.MarkDirty(drive)
	}
}
