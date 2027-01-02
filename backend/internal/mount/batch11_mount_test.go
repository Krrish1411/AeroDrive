//go:build linux && !android && (amd64 || arm64)

package mount

import (
	"context"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestFuseRenamePreservesZipEntryAndRejectsCycle(t *testing.T) {
	ctx := context.Background()
	ndb, err := vfs.OpenNormalDB(ctx, filepath.Join(t.TempDir(), "b11_fuse_ren.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	db := ndb.DB()
	now := time.Now().Unix()

	if _, err := db.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, zip_offset, zip_comp_size, zip_comp_method, is_trashed, created_at, updated_at)
VALUES
  ('z-src', 'root', 'a.txt', 'zip_entry', 'text/plain', 'doc', 12, 128, 12, 0, 0, ?, ?),
  ('f-dst', 'root', 'b.txt', 'file', 'text/plain', 'doc', 5, 0, 0, 0, 0, ?, ?),
  ('dir-a', 'root', 'dirA', 'folder', 'inode/directory', 'other', 0, 0, 0, 0, 0, ?, ?),
  ('dir-b', 'dir-a', 'dirB', 'folder', 'inode/directory', 'other', 0, 0, 0, 0, 0, ?, ?)`,
		now, now, now, now, now, now, now, now); err != nil {
		t.Fatalf("seed nodes: %v", err)
	}
	mgr := NewManager(ndb, nil, nil, nil, nil)
	rootDir := &fuseDirNode{mgr: mgr, drive: "normal", nodeID: vfs.NormalRootID}
	subDir := &fuseDirNode{mgr: mgr, drive: "normal", nodeID: "dir-b"}

	// M2-M11: moving dirA into its own descendant dirB must return EINVAL.
	if errno := rootDir.renameLocked(ctx, "dirA", subDir, "dirA", 0); errno != syscall.EINVAL {
		t.Fatalf("M2-M11: expected EINVAL moving folder into descendant, got %v", errno)
	}
	// M-H05: rename-replace preserves zip_entry type and zip_offset/zip_comp_size.
	if errno := rootDir.renameLocked(ctx, "a.txt", rootDir, "b.txt", 0); errno != 0 {
		t.Fatalf("M-H05: renameLocked failed with %v", errno)
	}
	var nt string
	var zo, zc int64
	if err := db.QueryRowContext(ctx, `SELECT node_type, zip_offset, zip_comp_size FROM nodes WHERE id = 'f-dst'`).Scan(&nt, &zo, &zc); err != nil {
		t.Fatalf("query f-dst: %v", err)
	}
	if nt != "zip_entry" || zo != 128 || zc != 12 {
		t.Fatalf("M-H05: got type=%q off=%d comp=%d, want zip_entry/128/12", nt, zo, zc)
	}
}

func TestFuseWriteHandleTruncateCapAndWaitCommit(t *testing.T) {
	adapter := NewAdapter(1, true, nil) // 1 MB cap
	mgr := NewManager(nil, nil, nil, adapter, nil)
	h := &fuseWriteHandle{mgr: mgr, drive: "normal", nodeID: "n1", name: "big.bin"}

	// M2-H08: truncate beyond CapMB must return EFBIG.
	limitBytes := int64(adapter.CapMB()) * 1024 * 1024
	if errno := h.truncateTo(context.Background(), limitBytes + 1); errno != syscall.EFBIG {
		t.Fatalf("M2-H08: expected EFBIG for truncate > CapMB (%d), got %v", limitBytes, errno)
	}

	// M-H06: waitCommitLocked blocks until committing transitions false + Broadcast.
	h.mu.Lock()
	h.committing = true
	h.commitCond = sync.NewCond(&h.mu)
	h.mu.Unlock()

	released := make(chan struct{})
	go func() {
		h.mu.Lock()
		h.waitCommitLocked()
		h.mu.Unlock()
		close(released)
	}()
	time.Sleep(15 * time.Millisecond)
	select {
	case <-released:
		t.Fatal("M-H06: waiter returned while committing=true")
	default:
	}
	h.mu.Lock()
	h.committing = false
	h.commitCond.Broadcast()
	h.mu.Unlock()
	select {
	case <-released:
	case <-time.After(time.Second):
		t.Fatal("M-H06: waiter did not wake after commit Broadcast")
	}
}

func TestFuseUnlinkRejectsDirectoryAndDedupCleansBlob(t *testing.T) {
	ctx := context.Background()
	ndb, err := vfs.OpenNormalDB(ctx, filepath.Join(t.TempDir(), "b11_fuse_unlink.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	db := ndb.DB()
	now := time.Now().Unix()

	if _, err := db.ExecContext(ctx, `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, blake3_hash, ref_count, dead_bytes, is_encrypted, created_at)
VALUES
  ('B-DUP', 'individual', 1001, 2, 10, 5, 'hash-dup', 1, 0, 0, ?),
  ('B-OLD', 'individual', 1001, 2, 11, 5, 'hash-old', 1, 0, 0, ?)`, now, now); err != nil {
		t.Fatalf("seed blobs: %v", err)
	}
	if _, err := db.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at)
VALUES
  ('d-only', 'root', 'sub', 'folder', 'inode/directory', 'other', 0, NULL, 0, ?, ?),
  ('n-old', 'root', 'same.txt', 'file', 'text/plain', 'doc', 5, 'B-OLD', 0, ?, ?),
  ('n-src', 'root', 'src.txt', 'file', 'text/plain', 'doc', 5, 'B-DUP', 0, ?, ?)`,
		now, now, now, now, now, now); err != nil {
		t.Fatalf("seed nodes: %v", err)
	}
	mgr := NewManager(ndb, nil, nil, nil, nil)
	rootDir := &fuseDirNode{mgr: mgr, drive: "normal", nodeID: vfs.NormalRootID}
	if errno := rootDir.Unlink(ctx, "sub"); errno != syscall.EISDIR {
		t.Fatalf("M2-H09: expected EISDIR unlinking folder, got %v", errno)
	}
	_, orphans, hit, err := commitFuseDedupInPlace(ctx, db, "n-new", vfs.NormalRootID, "same.txt", "text/plain", "doc", "hash-dup")
	if err != nil || !hit {
		t.Fatalf("M2-H10: commitFuseDedupInPlace failed hit=%v err=%v", hit, err)
	}
	if len(orphans) != 1 || orphans[0].msgID != 11 {
		t.Fatalf("M2-H10: expected orphan msgID 11 queued, got %+v", orphans)
	}
	cache := NewIdleFreeingLRUCache(1, 10*time.Second, 2*time.Second)
	cache.Close()
	cache.Restart()
	if cache.sweepEvery != 2*time.Second {
		t.Fatalf("M-L07: expected sweepEvery=2s preserved, got %v", cache.sweepEvery)
	}
	cache.Close()
}
