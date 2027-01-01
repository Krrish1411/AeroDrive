package api

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

type pendingDeleteRetry struct {
	attempts int
	until    time.Time
}

var (
	pendingDeleteMu      sync.Mutex
	pendingDeleteBackoff = make(map[int64]pendingDeleteRetry)
	deleteBackoffSteps   = []time.Duration{30 * time.Second, 2 * time.Minute, 10 * time.Minute, time.Hour}
)

func recordDeleteBackoff(ids []int64, now time.Time) {
	pendingDeleteMu.Lock()
	defer pendingDeleteMu.Unlock()
	for _, id := range ids {
		st := pendingDeleteBackoff[id]
		step := deleteBackoffSteps[min(st.attempts, len(deleteBackoffSteps)-1)]
		pendingDeleteBackoff[id] = pendingDeleteRetry{attempts: st.attempts + 1, until: now.Add(step)}
	}
}

func clearDeleteBackoff(ids []int64) {
	pendingDeleteMu.Lock()
	defer pendingDeleteMu.Unlock()
	for _, id := range ids {
		delete(pendingDeleteBackoff, id)
	}
}

func isDeleteBackedOff(id int64, now time.Time) bool {
	pendingDeleteMu.Lock()
	defer pendingDeleteMu.Unlock()
	st, ok := pendingDeleteBackoff[id]
	return ok && now.Before(st.until)
}

// deleteTelegramBlobs deletes Telegram messages for permanently removed or repacked blobs.
// Any failures (or offline state) are persisted into pending_tg_deletes for automatic retry.
func (s *Server) deleteTelegramBlobs(ctx context.Context, refs []vfs.TelegramBlobRef) {
	if len(refs) == 0 {
		return
	}
	byChannel := make(map[int64][]int)
	seen := make(map[[2]int64]bool)
	for _, ref := range refs {
		if ref.ChannelID <= 0 || ref.MessageID <= 0 {
			continue
		}
		k := [2]int64{ref.ChannelID, ref.MessageID}
		if seen[k] {
			continue
		}
		seen[k] = true
		byChannel[ref.ChannelID] = append(byChannel[ref.ChannelID], int(ref.MessageID))
	}
	if len(byChannel) == 0 {
		return
	}

	offline := s.IsOffline()

	for chID, msgIDs := range byChannel {
		if offline || s.deleteMsgs == nil {
			s.enqueuePendingTelegramDeletes(ctx, chID, msgIDs)
			continue
		}
		delCtx, cancel := context.WithTimeout(s.baseCtx, 25*time.Second)
		err := s.deleteMsgs(delCtx, chID, msgIDs)
		cancel()
		if err != nil {
			log.Printf("aerodrive: delete telegram messages (ch=%d count=%d) failed, queuing retry: %v", chID, len(msgIDs), err)
			s.enqueuePendingTelegramDeletes(ctx, chID, msgIDs)
		}
	}
}

func (s *Server) enqueuePendingTelegramDeletes(ctx context.Context, chID int64, msgIDs []int) {
	db := s.localStateDB()
	if db == nil {
		return
	}
	now := time.Now().Unix()
	for _, id := range msgIDs {
		if id <= 0 {
			continue
		}
		_, _ = db.ExecContext(ctx, `
INSERT OR IGNORE INTO pending_tg_deletes (channel_id, message_id, created_at)
VALUES (?, ?, ?)`, chID, int64(id), now)
	}
}

// DrainPendingTelegramDeletes retries queued Telegram message deletions in batches of 200 until empty.
func (s *Server) DrainPendingTelegramDeletes(ctx context.Context) int {
	db := s.localStateDB()
	if db == nil || s.deleteMsgs == nil {
		return 0
	}
	if s.IsOffline() {
		return 0
	}
	totalDrained := 0
	var lastID int64
	for {
		if ctx.Err() != nil {
			break
		}
		rows, err := db.QueryContext(ctx, `SELECT id, channel_id, message_id FROM pending_tg_deletes WHERE id > ? ORDER BY id ASC LIMIT 200`, lastID)
		if err != nil {
			break
		}
		now := time.Now()
		byChannel := make(map[int64][]int)
		rowIDsByCh := make(map[int64][]int64)
		rowCount := 0
		for rows.Next() {
			var rowID, chID, msgID int64
			if rows.Scan(&rowID, &chID, &msgID) == nil {
				if rowID > lastID {
					lastID = rowID
				}
				if chID > 0 && msgID > 0 {
					rowCount++
					if isDeleteBackedOff(rowID, now) {
						continue
					}
					byChannel[chID] = append(byChannel[chID], int(msgID))
					rowIDsByCh[chID] = append(rowIDsByCh[chID], rowID)
				}
			}
		}
		_ = rows.Close()
		if rowCount == 0 {
			break
		}
		batchDrained := 0
		for chID, msgIDs := range byChannel {
			delCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
			err := s.deleteMsgs(delCtx, chID, msgIDs)
			cancel()
			if err != nil {
				log.Printf("aerodrive: drain pending telegram deletes (ch=%d) failed: %v", chID, err)
				recordDeleteBackoff(rowIDsByCh[chID], time.Now())
				continue
			}
			clearDeleteBackoff(rowIDsByCh[chID])
			for _, id := range msgIDs {
				_, _ = db.ExecContext(ctx, `DELETE FROM pending_tg_deletes WHERE channel_id = ? AND message_id = ?`, chID, int64(id))
				batchDrained++
			}
		}
		totalDrained += batchDrained
		if rowCount < 200 {
			break
		}
		select {
		case <-ctx.Done():
			return totalDrained
		case <-time.After(350 * time.Millisecond):
		}
	}
	return totalDrained
}

// PurgeExpiredTrashAll runs the 30-day trash auto-purge on Normal Drive (and Vault if unlocked)
// and deletes any freed Telegram blobs.
func (s *Server) PurgeExpiredTrashAll(ctx context.Context) {
	s.cfgMu.RLock()
	retention := 30
	threshold := s.cfg.RepackDeadThresholdPct
	s.cfgMu.RUnlock()
	if retention <= 0 {
		retention = 30
	}
	if s.normalDB != nil && s.normalDB.DB() != nil {
		cutoff := time.Now().Unix() - int64(retention)*86400
		var expiredNormalIDs []string
		if rows, qErr := s.normalDB.DB().QueryContext(ctx, `SELECT id FROM nodes WHERE is_trashed = 1 AND trashed_at IS NOT NULL AND trashed_at < ?`, cutoff); qErr == nil {
			for rows.Next() {
				var id string
				if rows.Scan(&id) == nil {
					expiredNormalIDs = append(expiredNormalIDs, id)
				}
			}
			_ = rows.Close()
		}
		if res, err := vfs.PurgeExpiredTrash(ctx, s.normalDB.DB(), retention, threshold); err == nil && res.DeletedNodes > 0 {
			s.deleteTelegramBlobs(ctx, res.TelegramBlobsToDelete)
			if s.thumbPrune != nil && len(expiredNormalIDs) > 0 {
				go s.thumbPrune(s.baseCtx, "normal", expiredNormalIDs)
			}
			s.markDriveDirty("normal")
			s.hub.Broadcast("drive.refresh", map[string]any{"drive": "normal"})
		}
	}
	if s.vaultDB != nil && s.vaultDB.IsUnlocked() {
		if vdb, err := s.vaultDB.DB(); err == nil && vdb != nil {
			cutoff := time.Now().Unix() - int64(retention)*86400
			var expiredVaultIDs []string
			if rows, qErr := vdb.QueryContext(ctx, `SELECT id FROM nodes WHERE is_trashed = 1 AND trashed_at IS NOT NULL AND trashed_at < ?`, cutoff); qErr == nil {
				for rows.Next() {
					var id string
					if rows.Scan(&id) == nil {
						expiredVaultIDs = append(expiredVaultIDs, id)
					}
				}
				_ = rows.Close()
			}
			if res, err := vfs.PurgeExpiredTrash(ctx, vdb, retention, threshold); err == nil && res.DeletedNodes > 0 {
				s.persistVaultIfUnlocked(ctx)
				s.deleteTelegramBlobs(ctx, res.TelegramBlobsToDelete)
				if s.thumbPrune != nil && len(expiredVaultIDs) > 0 {
					go s.thumbPrune(s.baseCtx, "vault", expiredVaultIDs)
				}
				s.markDriveDirty("vault")
				s.hub.Broadcast("drive.refresh", map[string]any{"drive": "vault"})
			}
		}
	}
}
