package api

import (
	"context"
	"testing"
	"time"
)

func TestPauseGateNetworkOfflineBlocksAndResumes(t *testing.T) {
	g := newTransferPauseGate()
	g.SetNetworkOffline(true)

	done := make(chan error, 1)
	go func() {
		done <- g.WaitIfPaused(context.Background(), "job-1", nil)
	}()

	select {
	case err := <-done:
		t.Fatalf("WaitIfPaused returned early while offline: %v", err)
	case <-time.After(60 * time.Millisecond):
	}

	g.SetNetworkOffline(false)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("expected nil after resume, got %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("WaitIfPaused did not wake after SetNetworkOffline(false)")
	}
}

func TestClearThumbNegCache(t *testing.T) {
	thumbFlightMu.Lock()
	thumbNegCache["normal:test-neg"] = time.Now().Add(time.Minute)
	thumbFlightMu.Unlock()
	ClearThumbNegCache()
	thumbFlightMu.Lock()
	_, exists := thumbNegCache["normal:test-neg"]
	thumbFlightMu.Unlock()
	if exists {
		t.Fatalf("expected ClearThumbNegCache to clear entries")
	}
}
