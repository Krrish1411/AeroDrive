//go:build !windows

package pcsync

import (
	"context"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// M3-H12: FIFOs are skipped immediately by scheduleSettle and HandleFileReady.
func TestBatch13SkipsFIFO(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "pipe.fifo")
	if err := syscall.Mkfifo(fifo, 0o644); err != nil {
		t.Fatalf("mkfifo: %v", err)
	}
	var called atomic.Bool
	fw, err := NewFolderWatcher(nil, 10*time.Millisecond, func(_ SyncFolder, _ string) {
		called.Store(true)
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = fw.Close() }()
	folder := SyncFolder{ID: "f-fifo", LocalPath: dir}
	fw.scheduleSettle(folder, fifo)
	time.Sleep(30 * time.Millisecond)
	if called.Load() {
		t.Fatalf("scheduleSettle must skip FIFO")
	}

	var uploaded atomic.Bool
	su := NewSyncUploader(nil, func(_ context.Context, _ SyncFolder, _ string, _ string, _ int64) (string, bool, error) {
		uploaded.Store(true)
		return "n", false, nil
	}, nil)
	defer su.Close()
	su.HandleFileReady(folder, fifo)
	if uploaded.Load() {
		t.Fatalf("HandleFileReady must skip FIFO")
	}
}
