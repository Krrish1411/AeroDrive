package pcsync

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

// M-H01: repack commit must fail & roll back when a node was updated or trashed mid-repack.
func TestBatch13RepackCommitRejectsConcurrentUpdateOrTrash(t *testing.T) {
	ctx := context.Background()
	ndb, err := vfs.OpenNormalDB(ctx, filepath.Join(t.TempDir(), "normal_vfs.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	db := ndb.DB()

	if _, err := vfs.CreateFolder(ctx, db, "sf-1", vfs.NormalRootID, "Sync"); err != nil {
		t.Fatalf("CreateFolder: %v", err)
	}
	blobs := map[string][]byte{"b1": []byte("alpha"), "b2": []byte("beta")}
	for i, id := range []string{"b1", "b2"} {
		_, err = db.ExecContext(ctx, `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, blake3_hash, ref_count, dead_bytes, is_encrypted, created_at)
VALUES (?, 'individual', 100, 1, ?, ?, ?, 1, 0, 0, 1)`, id, i+10, len(blobs[id]), "h-"+id)
		if err != nil {
			t.Fatalf("insert blob %s: %v", id, err)
		}
		_, err = db.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at)
VALUES (?, 'sf-1', ?, 'file', 'text/plain', 'doc', ?, ?, 0, 1, 10)`, "n-"+id, id+".txt", len(blobs[id]), id)
		if err != nil {
			t.Fatalf("insert node %s: %v", id, err)
		}
	}
	// Extra newer blob that replaces b1 concurrently during commitFn.
	if _, err := db.ExecContext(ctx, `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, blake3_hash, ref_count, dead_bytes, is_encrypted, created_at)
VALUES ('b1-new', 'individual', 100, 1, 99, 9, 'h-new', 1, 0, 0, 2)`); err != nil {
		t.Fatalf("insert b1-new: %v", err)
	}

	var deleted []vfs.TelegramBlobRef
	_, err = RepackFolderToBundle(
		ctx, db, "sf-1", &repackMockFetcher{blobs: blobs},
		func(_ context.Context, _ string, r io.Reader) (CommittedBundle, error) {
			var buf bytes.Buffer
			_, _ = io.Copy(&buf, r)
			// Simulate concurrent overwrite of n-b1 right before tx runs.
			_, uErr := db.ExecContext(ctx, `UPDATE nodes SET blob_id = 'b1-new', updated_at = 20 WHERE id = 'n-b1'`)
			if uErr != nil {
				t.Fatalf("concurrent update: %v", uErr)
			}
			return CommittedBundle{BlobID: "zip-abort", ChannelID: 100, TopicID: 1, MessageID: 777, SizeBytes: int64(buf.Len())}, nil
		},
		func(_ context.Context, refs []vfs.TelegramBlobRef) {
			deleted = append(deleted, refs...)
		},
		nil,
	)
	if err == nil || !strings.Contains(err.Error(), "modified or trashed") {
		t.Fatalf("expected conflict error, got: %v", err)
	}
	// New zip blob must be cleaned up and node must keep b1-new.
	var zipCount int
	_ = db.QueryRowContext(ctx, `SELECT COUNT(1) FROM blobs WHERE id = 'zip-abort'`).Scan(&zipCount)
	if zipCount != 0 {
		t.Fatalf("expected aborted zip blob rolled back, found %d", zipCount)
	}
	var curBlob string
	_ = db.QueryRowContext(ctx, `SELECT blob_id FROM nodes WHERE id = 'n-b1'`).Scan(&curBlob)
	if curBlob != "b1-new" {
		t.Fatalf("expected n-b1 to keep b1-new, got %s", curBlob)
	}
	if len(deleted) != 1 || deleted[0].MessageID != 777 {
		t.Fatalf("expected aborted bundle message 777 deleted, got %+v", deleted)
	}
}

// M-H12: watchTree skips symlinks and continues watching siblings when one dir fails.
func TestBatch13WatchTreeSkipsSymlinksAndContinuesOnError(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("chmod 0000 permission test is POSIX-only")
	}
	root := t.TempDir()
	goodDir := filepath.Join(root, "aaa_good")
	badDir := filepath.Join(root, "bbb_bad")
	sibDir := filepath.Join(root, "ccc_sibling")
	extDir := t.TempDir()
	if err := os.MkdirAll(goodDir, 0o755); err != nil { t.Fatal(err) }
	if err := os.MkdirAll(badDir, 0o755); err != nil { t.Fatal(err) }
	if err := os.MkdirAll(sibDir, 0o755); err != nil { t.Fatal(err) }
	symPath := filepath.Join(root, "sym_ext")
	if err := os.Symlink(extDir, symPath); err != nil { t.Fatal(err) }
	_ = os.Chmod(badDir, 0o000)
	defer func() { _ = os.Chmod(badDir, 0o755) }()

	fw, err := NewFolderWatcher(nil, 20*time.Millisecond, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = fw.Close() }()
	_ = fw.watchTree(root)

	watched := make(map[string]bool)
	for _, p := range fw.watcher.WatchList() {
		watched[p] = true
	}
	if !watched[goodDir] || !watched[sibDir] {
		t.Fatalf("expected good and sibling dirs watched, got %v", fw.watcher.WatchList())
	}
	if watched[extDir] || watched[symPath] {
		t.Fatalf("expected symlink target NOT watched, got %v", fw.watcher.WatchList())
	}
}

// M-H19: Close() racing with settle/remove timers must never panic or invoke callbacks after Close.
func TestBatch13CloseRaceWithTimersNoPanic(t *testing.T) {
	dir := t.TempDir()
	filePath := filepath.Join(dir, "doc.txt")
	if err := os.WriteFile(filePath, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 40; i++ {
		var afterClose atomic.Bool
		var closed atomic.Bool
		fw, err := NewFolderWatcher(nil, 2*time.Millisecond, func(_ SyncFolder, _ string) {
			if closed.Load() {
				afterClose.Store(true)
			}
			time.Sleep(time.Millisecond)
		})
		if err != nil {
			t.Fatal(err)
		}
		fw.removeDebounce = 2 * time.Millisecond
		fw.SetOnRemove(func(_ SyncFolder, _ string) {
			if closed.Load() {
				afterClose.Store(true)
			}
		})
		f := SyncFolder{ID: "f1", LocalPath: dir}
		fw.scheduleSettle(f, filePath)
		fw.scheduleRemove(f, filepath.Join(dir, "gone.txt"))
		time.Sleep(2 * time.Millisecond)
		_ = fw.Close()
		closed.Store(true)
		time.Sleep(3 * time.Millisecond)
		if afterClose.Load() {
			t.Fatalf("callback ran after Close() returned on iteration %d", i)
		}
	}
}

// M-H21: Queued workers behind sem must NOT create a new context or upload after CancelFolder.
func TestBatch13CancelFolderTombstoneStopsQueuedWorkers(t *testing.T) {
	dir := t.TempDir()
	folder := SyncFolder{ID: "f-cancel", LocalPath: dir, Drive: "normal"}
	files := make([]string, 4)
	for i := range files {
		p := filepath.Join(dir, "file"+string(rune('0'+i))+".txt")
		if err := os.WriteFile(p, []byte("data"), 0o644); err != nil {
			t.Fatal(err)
		}
		files[i] = p
	}

	release := make(chan struct{})
	var started atomic.Int32
	var mu sync.Mutex
	var uploaded []string

	su := NewSyncUploader(nil, func(ctx context.Context, _ SyncFolder, _ string, relPath string, _ int64) (string, bool, error) {
		mu.Lock()
		uploaded = append(uploaded, relPath)
		mu.Unlock()
		started.Add(1)
		select {
		case <-release:
			return "n-" + relPath, false, nil
		case <-ctx.Done():
			return "", false, ctx.Err()
		}
	}, nil)
	defer su.Close()

	var wg sync.WaitGroup
	for _, p := range files {
		wg.Add(1)
		go func(fp string) {
			defer wg.Done()
			su.HandleFileReady(folder, fp)
		}(p)
	}
	// Wait until all 3 semaphore slots are occupied.
	deadline := time.Now().Add(2 * time.Second)
	for started.Load() < 3 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if started.Load() != 3 {
		t.Fatalf("expected 3 in-flight uploads, got %d", started.Load())
	}
	su.CancelFolder(folder.ID)
	close(release)
	wg.Wait()

	mu.Lock()
	defer mu.Unlock()
	if len(uploaded) != 3 {
		t.Fatalf("expected 4th queued file aborted by CancelFolder tombstone, uploaded=%v", uploaded)
	}
}

// M3-H12: FIFOs are skipped immediately by scheduleSettle and HandleFileReady.
func TestBatch13SkipsFIFO(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("mkfifo is POSIX-only")
	}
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

// M3-H13: Mid-upload modification must prevent recording stale size/mtime in sync_folder_files.
func TestBatch13SkipsRecordSyncedWhenFileChangesMidUpload(t *testing.T) {
	ctx := context.Background()
	ndb, err := vfs.OpenNormalDB(ctx, filepath.Join(t.TempDir(), "local_state.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	db := ndb.DB()

	dir := t.TempDir()
	fp := filepath.Join(dir, "note.txt")
	if err := os.WriteFile(fp, []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	folder := SyncFolder{ID: "f-drift", LocalPath: dir, Drive: "normal"}
	su := NewSyncUploader(db, func(_ context.Context, _ SyncFolder, path, _ string, _ int64) (string, bool, error) {
		// Modify file while upload is in flight.
		_ = os.WriteFile(path, []byte("v2-much-longer"), 0o644)
		return "node-v1", false, nil
	}, nil)
	defer su.Close()

	su.HandleFileReady(folder, fp)

	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(1) FROM sync_folder_files WHERE folder_id = ?`, folder.ID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("expected stale size/mtime NOT recorded after mid-upload edit, got %d rows", count)
	}
}
