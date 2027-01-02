package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func TestWSHubConcurrentBroadcastAndClientCount(t *testing.T) {
	hub := NewWSHub()
	if got := hub.ClientCount(); got != 0 {
		t.Fatalf("expected initial ClientCount 0, got %d", got)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			c := &wsClient{send: make(chan []byte, 4)}
			hub.mu.Lock()
			hub.clients[c] = struct{}{}
			hub.mu.Unlock()
			hub.Broadcast("test.ping", map[string]any{"id": id})
			hub.mu.Lock()
			delete(hub.clients, c)
			hub.mu.Unlock()
		}(i)
	}
	wg.Wait()
	if got := hub.ClientCount(); got != 0 {
		t.Fatalf("expected final ClientCount 0, got %d", got)
	}
}

func TestTransferCancelAndClearAbortsContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{runtimeState: runtimeState{hub: NewWSHub()}}
	s.registerTransferCancel("job-1", cancel)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/transfers/job-1/cancel", nil)
	req.SetPathValue("jobId", "job-1")
	s.handleCancelTransfer(httptest.NewRecorder(), req)
	s.unregisterTransferCancel("job-1")
	if ctx.Err() != context.Canceled {
		t.Fatalf("expected context.Canceled, got %v", ctx.Err())
	}
}
