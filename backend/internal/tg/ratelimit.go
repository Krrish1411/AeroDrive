package tg

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gotd/td/tgerr"
)

// DefaultCommitInterval enforces <= 18.75 sendMedia/deleteMessages commits/min.
const DefaultCommitInterval = 3200 * time.Millisecond

var (
	reFloodPremiumWait = regexp.MustCompile(`FLOOD_PREMIUM_WAIT_(\d+)`)
	reFloodWait        = regexp.MustCompile(`FLOOD_WAIT_(\d+)`)
)

// FloodWaitEvent is emitted on WebSocket topic "flood.wait".
type FloodWaitEvent struct {
	WorkerID      string `json:"worker_id"`
	Seconds       int    `json:"seconds"`
	IsPremiumWait bool   `json:"is_premium_wait"`
	ResumeAt      int64  `json:"resume_at"`
}

// WorkerLimiter tracks per-worker FLOOD_WAIT cooldowns using atomic UnixNano timestamps.
type WorkerLimiter struct {
	mu      sync.RWMutex
	blocked map[string]*atomic.Int64
	emit    func(eventType string, payload any)
}

// NewWorkerLimiter constructs a WorkerLimiter with optional WS event emitter.
func NewWorkerLimiter(emit func(eventType string, payload any)) *WorkerLimiter {
	return &WorkerLimiter{
		blocked: make(map[string]*atomic.Int64),
		emit:    emit,
	}
}

// ReportFloodWait inspects err for FLOOD_WAIT_X or FLOOD_PREMIUM_WAIT_X.
// If matched, it blocks workerID for X + 1s and emits a flood.wait telemetry event.
func (l *WorkerLimiter) ReportFloodWait(workerID string, err error) (time.Duration, bool) {
	if err == nil {
		return 0, false
	}
	wait, isPremium, ok := parseFloodWait(err)
	if !ok {
		return 0, false
	}

	effective := wait + time.Second
	resumeAt := time.Now().Add(effective)
	slot := l.getOrCreateSlot(workerID)

	// Keep the longest cooldown if concurrent RPCs report flood waits.
	targetNano := resumeAt.UnixNano()
	for {
		cur := slot.Load()
		if cur >= targetNano {
			break
		}
		if slot.CompareAndSwap(cur, targetNano) {
			break
		}
	}

	if l.emit != nil {
		l.emit("flood.wait", FloodWaitEvent{
			WorkerID:      workerID,
			Seconds:       int(effective / time.Second),
			IsPremiumWait: isPremium,
			ResumeAt:      resumeAt.Unix(),
		})
	}
	return effective, true
}

// RecordFloodWait records a global FLOOD_WAIT cooldown on the primary user worker.
func (l *WorkerLimiter) RecordFloodWait(wait time.Duration) {
	if l == nil || wait <= 0 {
		return
	}
	effective := wait + time.Second
	resumeAt := time.Now().Add(effective)
	slot := l.getOrCreateSlot("user")
	targetNano := resumeAt.UnixNano()
	for {
		cur := slot.Load()
		if cur >= targetNano || slot.CompareAndSwap(cur, targetNano) {
			break
		}
	}
	if l.emit != nil {
		l.emit("flood.wait", FloodWaitEvent{
			WorkerID: "user",
			Seconds:  int(effective / time.Second),
			ResumeAt: resumeAt.Unix(),
		})
	}
}

// IsBlocked reports whether workerID is currently cooling down from a flood wait.
func (l *WorkerLimiter) IsBlocked(workerID string) bool {
	l.mu.RLock()
	slot := l.blocked[workerID]
	l.mu.RUnlock()
	if slot == nil {
		return false
	}
	return time.Now().UnixNano() < slot.Load()
}

// WaitTurn sleeps until workerID's cooldown expires or ctx is cancelled.
func (l *WorkerLimiter) WaitTurn(ctx context.Context, workerID string) error {
	for {
		l.mu.RLock()
		slot := l.blocked[workerID]
		l.mu.RUnlock()
		if slot == nil {
			return ctx.Err()
		}
		remaining := time.Duration(slot.Load() - time.Now().UnixNano())
		if remaining <= 0 {
			return ctx.Err()
		}
		timer := time.NewTimer(remaining)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func (l *WorkerLimiter) getOrCreateSlot(workerID string) *atomic.Int64 {
	l.mu.RLock()
	slot := l.blocked[workerID]
	l.mu.RUnlock()
	if slot != nil {
		return slot
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if slot = l.blocked[workerID]; slot == nil {
		slot = &atomic.Int64{}
		l.blocked[workerID] = slot
	}
	return slot
}

func parseFloodWait(err error) (wait time.Duration, isPremium bool, ok bool) {
	var rpcErr *tgerr.Error
	if errors.As(err, &rpcErr) && strings.HasPrefix(rpcErr.Type, "FLOOD_PREMIUM_WAIT") {
		sec := rpcErr.Argument
		if sec < 0 {
			sec = 0
		}
		return time.Duration(sec) * time.Second, true, true
	}
	msg := err.Error()
	if m := reFloodPremiumWait.FindStringSubmatch(msg); len(m) == 2 {
		if sec, convErr := strconv.Atoi(m[1]); convErr == nil {
			return time.Duration(sec) * time.Second, true, true
		}
	}
	if d, matched := tgerr.AsFloodWait(err); matched {
		if d < 0 {
			d = 0
		}
		return d, false, true
	}
	if m := reFloodWait.FindStringSubmatch(msg); len(m) == 2 {
		if sec, convErr := strconv.Atoi(m[1]); convErr == nil {
			return time.Duration(sec) * time.Second, false, true
		}
	}
	return 0, false, false
}

// CommitQueue serializes sendMedia and deleteMessages calls at a minimum interval.
type CommitQueue struct {
	mu       sync.Mutex
	interval time.Duration
	nextAt   time.Time
}

// NewCommitQueue creates a CommitQueue with the given minimum interval (defaults to 3.2s).
func NewCommitQueue(interval time.Duration) *CommitQueue {
	if interval <= 0 {
		interval = DefaultCommitInterval
	}
	return &CommitQueue{interval: interval}
}

// Acquire reserves the next commit slot and waits until it arrives or ctx is cancelled.
func (q *CommitQueue) Acquire(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	q.mu.Lock()
	now := time.Now()
	prevNextAt := q.nextAt
	slotTime := now
	if q.nextAt.After(now) {
		slotTime = q.nextAt
	}
	reservedEnd := slotTime.Add(q.interval)
	q.nextAt = reservedEnd
	q.mu.Unlock()

	delay := time.Until(slotTime)
	if delay <= 0 {
		return nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		// Reclaim our reserved slot if no later caller has stacked past it.
		q.mu.Lock()
		if q.nextAt.Equal(reservedEnd) {
			q.nextAt = prevNextAt
		}
		q.mu.Unlock()
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
