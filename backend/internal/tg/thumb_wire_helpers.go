package tg

import (
	"context"
	"database/sql"

	"github.com/krrish1411/aerodrive/backend/internal/thumbs"
)

// SetDeleteQueueFn wires failed thumbnail pack deletions into local_state.db pending_tg_deletes.
func (t *ThumbSyncer) SetDeleteQueueFn(fn func(chID, msgID int64)) {
	t.normalMu.Lock()
	t.enqueueDelete = fn
	t.normalMu.Unlock()
}

// SetDeleteFailedFn wires batch failed thumbnail pack deletions into pending_tg_deletes.
func (t *ThumbSyncer) SetDeleteFailedFn(fn func(chID int64, msgIDs []int)) {
	t.normalMu.Lock()
	t.onDeleteFailed = fn
	t.normalMu.Unlock()
}

// SetVaultEpochFn wires the Vault epoch getter so stale post-lock async thumbnail jobs are dropped.
func (t *ThumbSyncer) SetVaultEpochFn(fn func() uint64) {
	t.vaultMu.Lock()
	t.vaultEpochFn = fn
	t.vaultMu.Unlock()
}

// Stop marks the syncer stopped and cancels pending debounce timers for clean shutdown.
func (t *ThumbSyncer) Stop() {
	if t == nil {
		return
	}
	t.stopped.Store(true)
	t.normalMu.Lock()
	if t.flushTimer != nil {
		t.flushTimer.Stop()
		t.flushTimer = nil
	}
	t.normalMu.Unlock()

	t.vaultMu.Lock()
	if t.vaultFlushTimer != nil {
		t.vaultFlushTimer.Stop()
		t.vaultFlushTimer = nil
	}
	t.vaultMu.Unlock()
}

func (t *ThumbSyncer) recordDeleteFailure(chID int64, msgIDs []int) {
	if len(msgIDs) == 0 || chID <= 0 {
		return
	}
	t.normalMu.Lock()
	batchFn := t.onDeleteFailed
	singleFn := t.enqueueDelete
	t.normalMu.Unlock()
	if batchFn != nil {
		batchFn(chID, msgIDs)
		return
	}
	if singleFn != nil {
		for _, id := range msgIDs {
			singleFn(chID, int64(id))
		}
	}
}

func (t *ThumbSyncer) tryHydrateActivePack(ctx context.Context, db *sql.DB, drive, kind string) {
	var blobID string
	var chID, msgID, sizeBytes int64
	err := db.QueryRowContext(ctx, `
SELECT id, channel_id, message_id, size_bytes FROM blobs
WHERE kind = ? AND size_bytes > 0 AND size_bytes < ? AND ref_count < ?
ORDER BY created_at DESC LIMIT 1`, kind, thumbs.ActivePackMaxBytes, thumbs.ActivePackMaxItems).Scan(&blobID, &chID, &msgID, &sizeBytes)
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
	if len(entries) >= thumbs.ActivePackMaxItems {
		return
	}
	rawPayload, _, _ := thumbs.StripPackFooter(packBytes)
	payloadLen := int64(len(rawPayload))
	if payloadLen <= 0 {
		return
	}
	validEntries := make([]thumbs.ActivePackEntry, 0, len(entries))
	for _, e := range entries {
		if e.NodeID == "" || e.Offset < 0 || e.Size <= 0 || e.Offset > payloadLen || e.Size > payloadLen-e.Offset {
			return
		}
		validEntries = append(validEntries, e)
	}
	if len(validEntries) == 0 {
		return
	}
	_ = t.packMgr.Hydrate(drive, blobID, msgID, rawPayload, validEntries)
}

func (t *ThumbSyncer) cleanupOrphanThumbPacks(ctx context.Context, db *sql.DB, kind string, fallbackChID int64) {
	rows, err := db.QueryContext(ctx, `
SELECT id, channel_id, message_id FROM blobs b
WHERE b.kind = ? AND NOT EXISTS (SELECT 1 FROM nodes n WHERE n.thumb_blob_id = b.id)`, kind)
	if err != nil {
		return
	}
	defer func() { _ = rows.Close() }()
	var delIDs []string
	byChannel := make(map[int64][]int)
	for rows.Next() {
		var id string
		var chID, msgID int64
		if rows.Scan(&id, &chID, &msgID) == nil {
			delIDs = append(delIDs, id)
			if msgID > 0 {
				if chID <= 0 {
					chID = fallbackChID
				}
				if chID > 0 {
					byChannel[chID] = append(byChannel[chID], int(msgID))
				}
			}
		}
	}
	for chID, delMsgs := range byChannel {
		if delErr := t.blobStore.DeleteMessages(ctx, chID, delMsgs); delErr != nil {
			t.recordDeleteFailure(chID, delMsgs)
		}
	}
	for _, id := range delIDs {
		_, _ = db.ExecContext(ctx, `DELETE FROM blobs WHERE id = ?`, id)
	}
}
