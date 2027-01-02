package pcsync

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestFolderWatcherRemoveDebounce(t *testing.T) {
	ctx := context.Background()
	ndb, err := vfs.OpenLocalDB(ctx, filepath.Join(t.TempDir(), "local_state.db"))
	if err != nil {
		t.Fatalf("OpenLocalDB failed: %v", err)
	}
	defer func() { _ = ndb.Close() }()

	watchDir := t.TempDir()
	deletedFile := filepath.Join(watchDir, "delete_me.txt")
	replacedFile := filepath.Join(watchDir, "atomic.txt")
	if err := os.WriteFile(deletedFile, []byte("bye"), 0o600); err != nil {
		t.Fatalf("write deletedFile: %v", err)
	}
	if err := os.WriteFile(replacedFile, []byte("v1"), 0o600); err != nil {
		t.Fatalf("write replacedFile: %v", err)
	}

	fw, err := NewFolderWatcher(ndb.DB(), 40*time.Millisecond, nil)
	if err != nil {
		t.Fatalf("NewFolderWatcher failed: %v", err)
	}
	defer func() { _ = fw.Close() }()

	var (
		mu      sync.Mutex
		removed []string
	)
	fw.SetOnRemove(func(_ SyncFolder, p string) {
		mu.Lock()
		removed = append(removed, filepath.Base(p))
		mu.Unlock()
	})

	if _, err := fw.AddFolder(ctx, watchDir, vfs.NormalRootID, "normal"); err != nil {
		t.Fatalf("AddFolder failed: %v", err)
	}
	if err := fw.LoadAndWatch(ctx); err != nil {
		t.Fatalf("LoadAndWatch failed: %v", err)
	}
	fw.removeDebounce = 250 * time.Millisecond
	fw.Start()

	// 1. Real delete -> must fire onRemove after 250ms debounce.
	if err := os.Remove(deletedFile); err != nil {
		t.Fatalf("remove deletedFile: %v", err)
	}
	// 2. Atomic rename-replace -> file still exists after 250ms -> must NOT fire onRemove.
	tmpSwap := filepath.Join(watchDir, "atomic.tmp")
	if err := os.WriteFile(tmpSwap, []byte("v2"), 0o600); err != nil {
		t.Fatalf("write tmpSwap: %v", err)
	}
	if err := os.Rename(tmpSwap, replacedFile); err != nil {
		t.Fatalf("rename replace: %v", err)
	}

	time.Sleep(450 * time.Millisecond)

	mu.Lock()
	got := append([]string{}, removed...)
	mu.Unlock()
	if len(got) != 1 || got[0] != "delete_me.txt" {
		t.Fatalf("expected only [delete_me.txt] removed, got %v", got)
	}
}
