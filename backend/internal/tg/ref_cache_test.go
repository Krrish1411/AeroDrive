package tg

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	gotdtg "github.com/gotd/td/tg"
)

type fakeRefResolver struct {
	calls atomic.Int64
	delay time.Duration
	gen   atomic.Int64
}

func (r *fakeRefResolver) ResolveDocumentLocation(_ context.Context, workerID string, _ int64, messageID int) (gotdtg.InputDocumentFileLocation, error) {
	r.calls.Add(1)
	if r.delay > 0 {
		time.Sleep(r.delay)
	}
	n := r.gen.Add(1)
	return gotdtg.InputDocumentFileLocation{
		ID:            int64(messageID),
		AccessHash:    n * 1000,
		FileReference: []byte(workerID + "-ref"),
	}, nil
}

type fakeChunkFetcher struct {
	expireFirst atomic.Bool
	attempts    atomic.Int64
	permanent   error
}

func (f *fakeChunkFetcher) FetchChunk(_ context.Context, _ string, _ gotdtg.InputDocumentFileLocation, _ int64, _ int) ([]byte, error) {
	n := f.attempts.Add(1)
	if f.permanent != nil {
		return nil, f.permanent
	}
	if n == 1 && f.expireFirst.Load() {
		return nil, errors.New("rpc error 400: FILE_REFERENCE_EXPIRED")
	}
	return []byte("CHUNK_OK"), nil
}

func TestWorkerRefCacheSingleflightCoalescingAndIsolation(t *testing.T) {
	ctx := context.Background()
	res := &fakeRefResolver{delay: 30 * time.Millisecond}
	cache := NewWorkerRefCache(20*time.Minute, res)

	// 20 concurrent calls for SAME (worker, messageID) must coalesce into 1 RPC.
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := cache.GetLocation(ctx, "bot-1", 1001, 42); err != nil {
				t.Errorf("GetLocation failed: %v", err)
			}
		}()
	}
	wg.Wait()

	if got := res.calls.Load(); got != 1 {
		t.Fatalf("expected 1 coalesced resolve RPC, got %d", got)
	}

	// Different worker MUST resolve its own separate location (never shared!).
	locUser, err := cache.GetLocation(ctx, "user", 1001, 42)
	if err != nil {
		t.Fatalf("user GetLocation failed: %v", err)
	}
	locBot, _ := cache.GetLocation(ctx, "bot-1", 1001, 42)
	if res.calls.Load() != 2 || locUser.AccessHash == locBot.AccessHash {
		t.Fatalf("expected isolated per-worker access_hash; calls=%d user=%d bot=%d", res.calls.Load(), locUser.AccessHash, locBot.AccessHash)
	}
}

func TestWorkerRefCacheFileReferenceExpiredSelfHealing(t *testing.T) {
	ctx := context.Background()
	res := &fakeRefResolver{}
	cache := NewWorkerRefCache(20*time.Minute, res)
	fetcher := &fakeChunkFetcher{}
	fetcher.expireFirst.Store(true)

	data, err := cache.FetchChunkWithRetry(ctx, fetcher, "bot-1", 1001, 99, 0, 512*1024)
	if err != nil || !bytes.Equal(data, []byte("CHUNK_OK")) {
		t.Fatalf("expected self-healed chunk, got %q err=%v", data, err)
	}
	if res.calls.Load() != 2 || fetcher.attempts.Load() != 2 {
		t.Fatalf("expected 2 resolves and 2 fetch attempts, got resolves=%d attempts=%d", res.calls.Load(), fetcher.attempts.Load())
	}

	// Non-reference error should NOT retry.
	permFetcher := &fakeChunkFetcher{permanent: errors.New("CONNECTION_RESET")}
	if _, err := cache.FetchChunkWithRetry(ctx, permFetcher, "bot-1", 1001, 99, 0, 512*1024); err == nil {
		t.Fatalf("expected permanent error")
	}
	if permFetcher.attempts.Load() != 1 {
		t.Fatalf("expected 1 attempt on permanent error, got %d", permFetcher.attempts.Load())
	}
}
