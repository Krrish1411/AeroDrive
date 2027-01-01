package main

import (
	"context"
	"database/sql"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/tg"
)

// enqueueOrphanOrSupersededBlob checks if blobID now has ref_count <= 0 in vfsDB;
// if so, it enqueues (channel_id, message_id) into localDB's pending_tg_deletes
// and removes the orphaned row from blobs.
func enqueueOrphanOrSupersededBlob(ctx context.Context, vfsDB, localDB *sql.DB, blobID string) {
	if vfsDB == nil || blobID == "" {
		return
	}
	var refs int
	if err := vfsDB.QueryRowContext(ctx, `SELECT COUNT(1) FROM nodes WHERE blob_id = ?`, blobID).Scan(&refs); err != nil || refs > 0 {
		return
	}
	var chID, msgID int64
	if err := vfsDB.QueryRowContext(ctx, `SELECT channel_id, message_id FROM blobs WHERE id = ?`, blobID).Scan(&chID, &msgID); err != nil {
		return
	}
	if localDB != nil && chID != 0 && msgID > 0 {
		_, _ = localDB.ExecContext(ctx, `
INSERT OR IGNORE INTO pending_tg_deletes (channel_id, message_id, created_at)
VALUES (?, ?, ?)`, chID, msgID, time.Now().Unix())
	}
	_, _ = vfsDB.ExecContext(ctx, `DELETE FROM blobs WHERE id = ?`, blobID)
}

// rollbackTelegramUpload attempts immediate Telegram deletion of an uncommitted upload
// and falls back to pending_tg_deletes in localDB if immediate deletion fails.
func rollbackTelegramUpload(blobStore *tg.GotdBlobStore, localDB *sql.DB, chatID, msgID int64) {
	if chatID == 0 || msgID <= 0 {
		return
	}
	if blobStore != nil {
		dCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		err := blobStore.DeleteMessages(dCtx, chatID, []int{int(msgID)})
		cancel()
		if err == nil {
			return
		}
	}
	if localDB != nil {
		_, _ = localDB.Exec(`
INSERT OR IGNORE INTO pending_tg_deletes (channel_id, message_id, created_at)
VALUES (?, ?, ?)`, chatID, msgID, time.Now().Unix())
	}
}
