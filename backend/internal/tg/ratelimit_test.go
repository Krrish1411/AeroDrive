package tg

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestRateLimitFloodWaitAndPremiumWait(t *testing.T) {
	var events []FloodWaitEvent
	lim := NewWorkerLimiter(func(evType string, payload any) {
		if evType == "flood.wait" {
			events = append(events, payload.(FloodWaitEvent))
		}
	})

	wait, ok := lim.ReportFloodWait("bot-1", errors.New("rpc error 420: FLOOD_WAIT_3"))
	if !ok || wait != 4*time.Second {
		t.Fatalf("expected 4s (3+1s) flood wait, got wait=%v ok=%v", wait, ok)
	}
	if !lim.IsBlocked("bot-1") || lim.IsBlocked("bot-2") {
		t.Fatalf("expected only bot-1 blocked")
	}

	pWait, pOk := lim.ReportFloodWait("bot-2", errors.New("FLOOD_PREMIUM_WAIT_2"))
	if !pOk || pWait != 3*time.Second {
		t.Fatalf("expected 3s (2+1s) premium flood wait, got wait=%v ok=%v", pWait, pOk)
	}
	if len(events) != 2 || events[0].IsPremiumWait || !events[1].IsPremiumWait {
		t.Fatalf("unexpected emitted flood.wait events: %+v", events)
	}

	// Non-flood error should be ignored.
	if _, ok := lim.ReportFloodWait("bot-3", errors.New("network timeout")); ok {
		t.Fatalf("non-flood error should not trigger cooldown")
	}

	// WaitTurn respects context cancellation immediately.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if err := lim.WaitTurn(ctx, "bot-1"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded, got %v", err)
	}
}

func TestRateLimitCommitQueueSpacingAndCancel(t *testing.T) {
	q := NewCommitQueue(60 * time.Millisecond)
	ctx := context.Background()

	start := time.Now()
	if err := q.Acquire(ctx); err != nil {
		t.Fatalf("first Acquire failed: %v", err)
	}
	if err := q.Acquire(ctx); err != nil {
		t.Fatalf("second Acquire failed: %v", err)
	}
	elapsed := time.Since(start)
	if elapsed < 50*time.Millisecond {
		t.Fatalf("expected >= 50ms spacing, got %v", elapsed)
	}

	cCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := q.Acquire(cCtx); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}
