package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestRAMPoolBudgetBackpressureAndSensitiveZeroing(t *testing.T) {
	pool := NewRAMBudgetPoolWithSlots(2)
	ctx := context.Background()

	b1, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatalf("Acquire b1 failed: %v", err)
	}
	b2, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatalf("Acquire b2 failed: %v", err)
	}
	if pool.InUse() != 2 {
		t.Fatalf("expected InUse=2, got %d", pool.InUse())
	}

	// Third Acquire must block and unblock immediately on ctx cancellation.
	cCtx, cancel := context.WithTimeout(ctx, 25*time.Millisecond)
	defer cancel()
	if _, err := pool.Acquire(cCtx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded on exhausted pool, got %v", err)
	}

	// Sensitive release must zero buffer bytes before recycling.
	copy(b1.Data, []byte("SECRET_VAULT_BYTES"))
	b1.Sensitive = true
	pool.Release(b1)
	pool.Release(b2)

	if pool.InUse() != 0 {
		t.Fatalf("expected 0 leaked slots, got %d", pool.InUse())
	}

	reused, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatalf("re-acquire failed: %v", err)
	}
	if bytes.Contains(reused.Data[:32], []byte("SECRET_VAULT_BYTES")) {
		t.Fatalf("sensitive vault bytes were not wiped on Release")
	}
	pool.Release(reused)
}

func TestRAMPoolRecommendedWindow(t *testing.T) {
	if got := RecommendedWindow(64); got != 12 {
		t.Fatalf("expected Android window 12, got %d", got)
	}
	if got := RecommendedWindow(256); got != 32 {
		t.Fatalf("expected Desktop window 32, got %d", got)
	}
}

func TestRAMPoolReorderRingOutOfOrderSequentialFlush(t *testing.T) {
	pool := NewRAMBudgetPoolWithSlots(16)
	ring := NewReorderRing(pool, 0, 8)
	ctx := context.Background()

	var out bytes.Buffer
	done := make(chan error, 1)
	go func() {
		done <- ring.Drain(ctx, &out, nil)
	}()

	const totalChunks = 6
	var wg sync.WaitGroup
	// Push in reverse order to verify strict sequential reordering.
	for seq := totalChunks - 1; seq >= 0; seq-- {
		wg.Add(1)
		go func(s int) {
			defer wg.Done()
			buf, err := pool.Acquire(ctx)
			if err != nil {
				t.Errorf("Acquire seq %d failed: %v", s, err)
				return
			}
			payload := []byte(fmt.Sprintf("[%d]", s))
			buf.N = copy(buf.Data, payload)
			if err := ring.Push(ctx, int64(s), buf); err != nil {
				t.Errorf("Push seq %d failed: %v", s, err)
			}
		}(seq)
	}
	wg.Wait()
	ring.Close()

	if err := <-done; err != nil {
		t.Fatalf("Drain failed: %v", err)
	}
	want := "[0][1][2][3][4][5]"
	if out.String() != want {
		t.Fatalf("expected %q, got %q", want, out.String())
	}
	if pool.InUse() != 0 {
		t.Fatalf("expected 0 leaked pool slots after Drain, got %d", pool.InUse())
	}
}

func TestReorderRingCancelUnblocksPushAndDrain(t *testing.T) {
	pool := NewRAMBudgetPoolWithSlots(4)
	ring := NewReorderRing(pool, 0, 2)
	ctx, cancel := context.WithCancel(context.Background())

	var out bytes.Buffer
	drainDone := make(chan error, 1)
	go func() {
		drainDone <- ring.Drain(ctx, &out, nil)
	}()

	buf, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatalf("Acquire failed: %v", err)
	}
	pushDone := make(chan error, 1)
	go func() {
		// seq 5 is beyond window=2 while seq 0 never arrives, so Push blocks.
		pushDone <- ring.Push(ctx, 5, buf)
	}()

	time.Sleep(25 * time.Millisecond)
	cancel()

	select {
	case <-pushDone:
	case <-time.After(150 * time.Millisecond):
		t.Fatalf("Push stayed deadlocked after context cancel")
	}
	select {
	case <-drainDone:
	case <-time.After(150 * time.Millisecond):
		t.Fatalf("Drain stayed deadlocked after context cancel")
	}
	if pool.InUse() != 0 {
		t.Fatalf("expected 0 leaked pool slots after cancel, got %d", pool.InUse())
	}
}
