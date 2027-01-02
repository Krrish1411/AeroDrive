package api

import (
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

type pendingDeleteRetry struct {
	attempts int
	until    time.Time
}

var (
	pendingDeleteMu       sync.Mutex
	pendingDeleteBackoff  = make(map[int64]pendingDeleteRetry)
	deleteBackoffSteps    = []time.Duration{30 * time.Second, 2 * time.Minute, 10 * time.Minute, time.Hour}
	droppedPendingDeletes atomic.Int64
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

// DroppedPendingDeleteCount returns how many pending_tg_deletes rows were abandoned after exhausting retries/age.
func DroppedPendingDeleteCount() int64 {
	return droppedPendingDeletes.Load()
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

func pruneAbsentDeleteBackoff(present map[int64]bool) {
	pendingDeleteMu.Lock()
	defer pendingDeleteMu.Unlock()
	for id := range pendingDeleteBackoff {
		if !present[id] {
			delete(pendingDeleteBackoff, id)
		}
	}
}

func isDeleteBackedOff(id int64, now time.Time) bool {
	pendingDeleteMu.Lock()
	defer pendingDeleteMu.Unlock()
	st, ok := pendingDeleteBackoff[id]
	return ok && now.Before(st.until)
}
