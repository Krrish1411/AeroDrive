package engine

import (
	"context"
	"errors"
	"testing"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
)

func TestStreamChunkCacheWipeVaultRejectsInflightFetch(t *testing.T) {
	cache := NewStreamChunkCache(DefaultStreamCacheBytes)
	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan []byte, 1)

	go func() {
		data, err := cache.GetOrFetch(context.Background(), "1001:99", 0, true, func(_ context.Context) ([]byte, error) {
			close(started)
			<-release
			return []byte("TOP_SECRET_VAULT_PLAINTEXT"), nil
		})
		if !errors.Is(err, crypto.ErrVaultLocked) {
			t.Errorf("expected ErrVaultLocked, got: %v", err)
		}
		done <- data
	}()

	<-started
	cache.WipeVault()
	close(release)
	got := <-done
	if len(got) != 0 {
		t.Fatalf("expected stale post-lock Vault fetch to be dropped/zeroed, got %d bytes", len(got))
	}
	cache.mu.Lock()
	entries := len(cache.entries)
	cache.mu.Unlock()
	if entries != 0 {
		t.Fatalf("expected 0 cached entries after stale Vault fetch, got %d", entries)
	}
}
