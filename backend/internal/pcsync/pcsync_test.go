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

func TestShouldIgnorePathPatterns(t *testing.T) {
	ignored := []string{
		"/repo/.git/config",
		"/app/node_modules/pkg/index.js",
		"/dl/movie.crdownload",
		"/dl/file.part",
		"/dl/swap.tmp",
		"/docs/~$report.docx",
		"/pics/.DS_Store",
		"/pics/Thumbs.db",
		"/sync/.luciole1234",
		"/sync/.goutputstream-XYZ",
		"/sync/doc.txt.part",
		"/sync/notes.md~",
		"/sync/.fuse_hidden0001",
		"/sync/.~lock.sheet.xlsx#",
		"/sync/#draft#",
		"/sync/.Trash-1000/old.txt",
	}
	for _, p := range ignored {
		if !ShouldIgnorePath(p) {
			t.Fatalf("expected path %q to be ignored", p)
		}
	}
	if ShouldIgnorePath("/pics/vacation.jpg") {
		t.Fatalf("valid photo path should not be ignored")
	}
}

func TestFolderWatcherSettleAndCRUD(t *testing.T) {
	ctx := context.Background()
	ndb, err := vfs.OpenLocalDB(ctx, filepath.Join(t.TempDir(), "local_state.db"))
	if err != nil {
		t.Fatalf("OpenLocalDB failed: %v", err)
	}
	defer func() { _ = ndb.Close() }()

	var (
		mu    sync.Mutex
		ready []string
	)
	fw, err := NewFolderWatcher(ndb.DB(), 40*time.Millisecond, func(_ SyncFolder, p string) {
		mu.Lock()
		ready = append(ready, filepath.Base(p))
		mu.Unlock()
	})
	if err != nil {
		t.Fatalf("NewFolderWatcher failed: %v", err)
	}
	defer func() { _ = fw.Close() }()

	watchDir := t.TempDir()
	f, err := fw.AddFolder(ctx, watchDir, vfs.NormalRootID, "normal")
	if err != nil {
		t.Fatalf("AddFolder failed: %v", err)
	}
	folders, err := fw.ListFolders(ctx)
	if err != nil || len(folders) != 1 || folders[0].ID != f.ID {
		t.Fatalf("ListFolders mismatch: %+v err=%v", folders, err)
	}

	_ = os.WriteFile(filepath.Join(watchDir, "ignore.part"), []byte("partial"), 0o600)
	_ = os.WriteFile(filepath.Join(watchDir, "photo.jpg"), []byte("settled-data"), 0o600)

	queued, err := fw.ScanNow(ctx)
	if err != nil || queued != 1 {
		t.Fatalf("expected 1 queued file (ignoring .part), got queued=%d err=%v", queued, err)
	}

	time.Sleep(120 * time.Millisecond)
	mu.Lock()
	got := append([]string{}, ready...)
	mu.Unlock()
	if len(got) != 1 || got[0] != "photo.jpg" {
		t.Fatalf("expected [photo.jpg] ready after settle, got %v", got)
	}

	if err := fw.RemoveFolder(ctx, f.ID); err != nil {
		t.Fatalf("RemoveFolder failed: %v", err)
	}
	folders, _ = fw.ListFolders(ctx)
	if len(folders) != 0 {
		t.Fatalf("expected 0 folders after remove, got %+v", folders)
	}
}

func TestFFmpegProbeNeverPanics(t *testing.T) {
	probe := NewFFmpegThumbProbe()
	if probe == nil {
		t.Fatalf("expected non-nil FFmpegThumbProbe")
	}
	_ = probe.Available()
	thumb, err := probe.ExtractVideoThumbWebP(context.Background(), "/nonexistent/video.mp4")
	if err == nil && len(thumb) > 0 {
		t.Fatalf("expected nonexistent video thumb extraction to fail or return empty bytes, got %d bytes", len(thumb))
	}
}

func TestFolderWatcherLoadAndWatchAndIdempotentClose(t *testing.T) {
	ctx := context.Background()
	ndb, err := vfs.OpenLocalDB(ctx, filepath.Join(t.TempDir(), "local_state.db"))
	if err != nil {
		t.Fatalf("OpenLocalDB failed: %v", err)
	}
	defer func() { _ = ndb.Close() }()

	watchDir := t.TempDir()
	fw1, err := NewFolderWatcher(ndb.DB(), 40*time.Millisecond, nil)
	if err != nil {
		t.Fatalf("NewFolderWatcher 1 failed: %v", err)
	}
	if _, err := fw1.AddFolder(ctx, watchDir, vfs.NormalRootID, "normal"); err != nil {
		t.Fatalf("AddFolder failed: %v", err)
	}
	if err := fw1.Close(); err != nil {
		t.Fatalf("first Close failed: %v", err)
	}
	if err := fw1.Close(); err != nil {
		t.Fatalf("second Close must be idempotent, got: %v", err)
	}

	// Simulate process restart: new FolderWatcher must hydrate persisted sync_folders.
	fw2, err := NewFolderWatcher(ndb.DB(), 40*time.Millisecond, nil)
	if err != nil {
		t.Fatalf("NewFolderWatcher 2 failed: %v", err)
	}
	defer func() { _ = fw2.Close() }()
	if err := fw2.LoadAndWatch(ctx); err != nil {
		t.Fatalf("LoadAndWatch failed: %v", err)
	}
	if _, ok := fw2.matchFolder(filepath.Join(watchDir, "new.txt")); !ok {
		t.Fatalf("expected hydrated watcher to match %s", watchDir)
	}
}
