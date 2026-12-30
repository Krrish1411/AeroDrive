package api

import (
	"context"
	"fmt"
	"sync"
)

// Shutdown closes active WebSocket clients and drains subsystems concurrently within ctx.
func (s *Server) Shutdown(ctx context.Context) error {
	if s.baseCancel != nil {
		s.baseCancel()
	}
	if s.qrMgr != nil {
		s.qrMgr.Cancel()
	}
	s.hub.Close()
	var wg sync.WaitGroup
	var httpErr error
	var errMu sync.Mutex
	if s.cloudSync != nil {
		wg.Add(1)
		go func() { defer wg.Done(); s.cloudSync.Stop() }()
	}
	if s.pcSync != nil {
		wg.Add(1)
		go func() { defer wg.Done(); _ = s.pcSync.Close() }()
	}
	if s.mountMgr != nil {
		wg.Add(1)
		go func() { defer wg.Done(); _ = s.mountMgr.Unmount() }()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		if err := s.httpSrv.Shutdown(ctx); err != nil {
			errMu.Lock()
			httpErr = fmt.Errorf("api.server.shutdown: %w", err)
			errMu.Unlock()
		}
	}()
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
	}
	if s.ownsLocalDB && s.localDB != nil {
		_ = s.localDB.Close()
	}
	errMu.Lock()
	defer errMu.Unlock()
	return httpErr
}
