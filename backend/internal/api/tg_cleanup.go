package api

import (
	"context"
	"database/sql"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

const (
	maxPendingDeleteAttempts = 12
	pendingDeleteMaxAgeSec   = 14 * 24 * 3600 // 14 days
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

func init() {
	vfs.RegisterResetLocalStateHook(ResetPendingDeleteBackoff)
}

// ResetPendingDeleteBackoff clears the in-memory retry backoff map.
func ResetPendingDeleteBackoff() {
	pendingDeleteMu.Lock()
	clear(pendingDeleteBackoff)
	pendingDeleteMu.Unlock()
}

func isChannelPermanentTGDeleteErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToUpper(err.Error())
	return strings.Contains(msg, "CHANNEL_INVALID") ||
		strings.Contains(msg, "CHAT_WRITE_FORBIDDEN")
}

func isPermanentTGDeleteErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToUpper(err.Error())
	return strings.Contains(msg, "MESSAGE_ID_INVALID") ||
		strings.Contains(msg, "MESSAGE_DELETE_FORBIDDEN") ||
		isChannelPermanentTGDeleteErr(err)
}

func (s *Server) drainChannelDeletesWithBisect(ctx context.Context, db *sql.DB, chID int64, msgIDs []int, rowIDs []int64) int {
	if len(msgIDs) == 0 || ctx.Err() != nil {
		return 0
	}
	delCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	err := s.deleteMsgs(delCtx, chID, msgIDs)
	cancel()
	if err == nil {
		clearDeleteBackoff(rowIDs)
		for _, id := range msgIDs {
			_, _ = db.ExecContext(ctx, `DELETE FROM pending_tg_deletes WHERE channel_id = ? AND message_id = ?`, chID, int64(id))
		}
		return len(msgIDs)
	}
	if isChannelPermanentTGDeleteErr(err) || (isPermanentTGDeleteErr(err) && len(msgIDs) == 1) {
		log.Printf("aerodrive: drain pending telegram deletes dropping permanent failure (ch=%d count=%d): %v", chID, len(msgIDs), err)
		clearDeleteBackoff(rowIDs)
		for _, rowID := range rowIDs {
			_, _ = db.ExecContext(ctx, `DELETE FROM pending_tg_deletes WHERE id = ?`, rowID)
		}
		return 0
	}
	if isPermanentTGDeleteErr(err) && len(msgIDs) > 1 {
		mid := len(msgIDs) / 2
		return s.drainChannelDeletesWithBisect(ctx, db, chID, msgIDs[:mid], rowIDs[:mid]) +
			s.drainChannelDeletesWithBisect(ctx, db, chID, msgIDs[mid:], rowIDs[mid:])
	}
	log.Printf("aerodrive: drain pending telegram deletes (ch=%d) failed: %v", chID, err)
	errMsg := err.Error()
	if len(errMsg) > 200 {
		errMsg = errMsg[:200]
	}
	recordDeleteBackoff(rowIDs, time.Now())
	for _, rowID := range rowIDs {
		_, _ = db.ExecContext(ctx, `UPDATE pending_tg_deletes SET attempts = attempts + 1, last_error = ? WHERE id = ?`, errMsg, rowID)
	}
	return 0
}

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
		if ref.ChannelID == 0 || ref.MessageID <= 0 {
			continue
		}
		if ref.ChannelID < 0 {
			log.Printf("aerodrive: deleteTelegramBlobs skipping negative channel_id=%d msg_id=%d", ref.ChannelID, ref.MessageID)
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
		base := s.baseCtx
		if base == nil {
			base = context.Background()
		}
		delCtx, cancel := context.WithTimeout(base, 25*time.Second)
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
		rows, err := db.QueryContext(ctx, `SELECT id, channel_id, message_id, created_at, attempts FROM pending_tg_deletes WHERE id > ? ORDER BY id ASC LIMIT 200`, lastID)
		if err != nil {
			break
		}
		now := time.Now()
		nowUnix := now.Unix()
		byChannel := make(map[int64][]int)
		rowIDsByCh := make(map[int64][]int64)
		var dropIDs []int64
		rowCount := 0
		for rows.Next() {
			var rowID, chID, msgID, createdAt int64
			var attempts int
			if rows.Scan(&rowID, &chID, &msgID, &createdAt, &attempts) == nil {
				rowCount++
				if rowID > lastID {
					lastID = rowID
				}
				if attempts >= maxPendingDeleteAttempts || (createdAt > 0 && nowUnix-createdAt > pendingDeleteMaxAgeSec) {
					dropIDs = append(dropIDs, rowID)
					continue
				}
				if chID > 0 && msgID > 0 {
					if isDeleteBackedOff(rowID, now) {
						continue
					}
					byChannel[chID] = append(byChannel[chID], int(msgID))
					rowIDsByCh[chID] = append(rowIDsByCh[chID], rowID)
				}
			}
		}
		_ = rows.Close()
		if len(dropIDs) > 0 {
			clearDeleteBackoff(dropIDs)
			for _, id := range dropIDs {
				_, _ = db.ExecContext(ctx, `DELETE FROM pending_tg_deletes WHERE id = ?`, id)
			}
		}
		if rowCount == 0 {
			break
		}
		batchDrained := 0
		for chID, msgIDs := range byChannel {
			batchDrained += s.drainChannelDeletesWithBisect(ctx, db, chID, msgIDs, rowIDsByCh[chID])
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
		if res, err := vfs.PurgeExpiredTrash(ctx, s.normalDB.DB(), retention, threshold); err == nil && res.DeletedNodes > 0 {
			s.deleteTelegramBlobs(ctx, res.TelegramBlobsToDelete)
			if s.thumbPrune != nil && len(res.DeletedNodeIDs) > 0 {
				idsCopy := append([]string(nil), res.DeletedNodeIDs...)
				s.spawnBG(func(bgCtx context.Context) { s.thumbPrune(bgCtx, "normal", idsCopy) })
			}
			s.markDriveDirty("normal")
			s.hub.Broadcast("drive.refresh", map[string]any{"drive": "normal"})
		}
	}
	if s.vaultDB != nil && s.vaultDB.IsUnlocked() {
		if vdb, err := s.vaultDB.DB(); err == nil && vdb != nil {
			if res, err := vfs.PurgeExpiredTrash(ctx, vdb, retention, threshold); err == nil && res.DeletedNodes > 0 {
				if pErr := s.persistVaultIfUnlocked(ctx); pErr != nil {
					log.Printf("aerodrive: purge expired vault trash persist failed, skipping blob delete: %v", pErr)
				} else {
					s.deleteTelegramBlobs(ctx, res.TelegramBlobsToDelete)
				}
				if s.thumbPrune != nil && len(res.DeletedNodeIDs) > 0 {
					idsCopy := append([]string(nil), res.DeletedNodeIDs...)
					s.spawnBG(func(bgCtx context.Context) { s.thumbPrune(bgCtx, "vault", idsCopy) })
				}
				s.markDriveDirty("vault")
				s.hub.Broadcast("drive.refresh", map[string]any{"drive": "vault"})
			}
		}
	}
}
