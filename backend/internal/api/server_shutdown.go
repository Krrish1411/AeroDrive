package api

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"sync"
	"time"
)

func (s *Server) serveHTTP(ln net.Listener) {
	if err := s.httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Printf("api.server.serve: %v", err)
	}
}

// Shutdown flushes Vault state, drains ingress/watchers in order, and stops subsystems within ctx.
func (s *Server) Shutdown(ctx context.Context) error {
	// Step 1: Flush Vault thumbnails and encrypted state before stopping subsystems, then zero keys.
	if s.vaultHolder != nil && s.vaultHolder.IsUnlocked() {
		if s.vaultThumbFlush != nil {
			tCtx, tCancel := context.WithTimeout(ctx, 3*time.Second)
			if err := s.vaultThumbFlush(tCtx); err != nil {
				log.Printf("api.server.shutdown: vault thumb flush: %v", err)
			}
			tCancel()
		}
		pCtx, pCancel := context.WithTimeout(ctx, 4*time.Second)
		if err := s.persistVaultIfUnlocked(pCtx); err != nil {
			log.Printf("api.server.shutdown: vault persist: %v", err)
		}
		pCancel()
		s.vaultHolder.Lock("shutdown")
	}

	// Step 2: Stop ingress and watchers cleanly in deterministic order.
	if s.baseCancel != nil {
		s.baseCancel()
	}
	if s.qrMgr != nil {
		s.qrMgr.Cancel()
	}
	s.hub.Close()

	httpCtx, httpCancel := context.WithTimeout(ctx, 4*time.Second)
	var httpErr error
	if err := s.httpSrv.Shutdown(httpCtx); err != nil {
		httpErr = fmt.Errorf("api.server.shutdown: %w", err)
	}
	httpCancel()

	var wg sync.WaitGroup
	if s.mountMgr != nil {
		wg.Add(1)
		go func() { defer wg.Done(); _ = s.mountMgr.Unmount() }()
	}
	if s.pcSync != nil {
		wg.Add(1)
		go func() { defer wg.Done(); _ = s.pcSync.Close() }()
	}
	if s.pcSyncUploader != nil {
		wg.Add(1)
		go func() { defer wg.Done(); s.pcSyncUploader.Close() }()
	}
	mountPC := make(chan struct{})
	go func() { wg.Wait(); close(mountPC) }()
	allDone := false
	select {
	case <-mountPC:
		allDone = true
	case <-ctx.Done():
	}

	if s.cloudSync != nil {
		csDone := make(chan struct{})
		go func() { s.cloudSync.Stop(); close(csDone) }()
		select {
		case <-csDone:
		case <-ctx.Done():
			allDone = false
		}
	}

	// Step 3: Close localDB only after all subsystem goroutines have exited cleanly.
	if s.ownsLocalDB && s.localDB != nil {
		if allDone {
			_ = s.localDB.Close()
		} else {
			log.Printf("api.server.shutdown: skipping localDB.Close because shutdown timed out")
		}
	}
	return httpErr
}
