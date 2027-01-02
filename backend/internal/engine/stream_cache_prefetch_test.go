package engine

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func TestCancelStalePrefetchesOnNonContiguousSeek(t *testing.T) {
	cache := NewStreamChunkCache(4 * 1024 * 1024)
	const block = int64(512 * 1024)
	cancelled := make(chan struct{}, 2)
	var started atomic.Int32

	// Launch two prefetches at block 0 and block 1 for "vid-1".
	for _, off := range []int64{0, block} {
		ok := cache.PrefetchAsync(context.Background(), "vid-1", off, false, func(ctx context.Context) ([]byte, error) {
			started.Add(1)
			<-ctx.Done()
			cancelled <- struct{}{}
			return nil, ctx.Err()
		})
		if !ok {
			t.Fatalf("expected prefetch at off=%d to start", off)
		}
	}

	deadline := time.Now().Add(time.Second)
	for started.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if started.Load() != 2 {
		t.Fatalf("expected 2 prefetches running, got %d", started.Load())
	}

	// Non-contiguous seek to block 10 must cancel both stale prefetches.
	cache.CancelStalePrefetches("vid-1", 10*block, block)

	for i := 0; i < 2; i++ {
		select {
		case <-cancelled:
		case <-time.After(2 * time.Second):
			t.Fatalf("M2-M12: stale prefetch %d was not cancelled", i+1)
		}
	}
}
