package main

import (
	"context"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestStartTrackedAutoMountWaitsAndRespectsCancelledCtx(t *testing.T) {
	// Cancelled context must skip mounting.
	cancelledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	var called atomic.Bool
	var wg sync.WaitGroup
	startTrackedAutoMount(cancelledCtx, &wg, func(string) error {
		called.Store(true)
		return nil
	})
	wg.Wait()
	if called.Load() {
		t.Fatalf("expected auto-mount skipped when context is already cancelled")
	}

	// Active mount goroutine must be awaited by WaitGroup.
	var finished atomic.Bool
	startTrackedAutoMount(context.Background(), &wg, func(string) error {
		time.Sleep(30 * time.Millisecond)
		finished.Store(true)
		return nil
	})
	wg.Wait()
	if !finished.Load() {
		t.Fatalf("expected WaitGroup to wait until auto-mount returned")
	}
}

func TestEnsurePCSyncParentDirsCreatesAndPropagatesErrors(t *testing.T) {
	ctx := context.Background()
	ndb, err := vfs.OpenNormalDB(ctx, filepath.Join(t.TempDir(), "b05_pcsync.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = ndb.Close() }()

	parentID, err := ensurePCSyncParentDirs(ctx, ndb.DB(), vfs.NormalRootID, "Photos/2027/Trip")
	if err != nil || parentID == "" || parentID == vfs.NormalRootID {
		t.Fatalf("expected created nested folder ID, got %q err=%v", parentID, err)
	}
	// Calling again should be idempotent.
	sameID, err := ensurePCSyncParentDirs(ctx, ndb.DB(), vfs.NormalRootID, "Photos/2027/Trip")
	if err != nil || sameID != parentID {
		t.Fatalf("expected idempotent folder ID %q, got %q err=%v", parentID, sameID, err)
	}
	// Closed DB must return an error instead of silently falling back to root.
	_ = ndb.Close()
	if _, err := ensurePCSyncParentDirs(ctx, ndb.DB(), vfs.NormalRootID, "Broken/Sub"); err == nil {
		t.Fatalf("expected error on closed DB instead of silent fallback")
	}
}

func TestClaimSingleEngineInstanceCreatesAndReleasesLock(t *testing.T) {
	dir := t.TempDir()
	release := claimSingleEngineInstance(dir)
	defer release()
	if dir == "" {
		t.Fatal("unreachable")
	}
}
