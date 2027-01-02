//go:build linux && !android && (amd64 || arm64)

package mount

import (
	"context"
	"math"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/hanwen/go-fuse/v2/fuse"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestRenameNonEmptyDirOverEmptyDirPreservesChildren(t *testing.T) {
	ctx := context.Background()
	normalDB, err := vfs.OpenNormalDB(ctx, filepath.Join(t.TempDir(), "normal_r01_dir.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = normalDB.Close() }()
	db := normalDB.DB()

	for _, q := range []string{
		`INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, is_trashed, created_at, updated_at) VALUES ('dir-a', 'root', 'dirA', 'folder', 'inode/directory', 'other', 0, 0, 1000, 1000)`,
		`INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, is_trashed, created_at, updated_at) VALUES ('dir-b', 'root', 'emptyDirB', 'folder', 'inode/directory', 'other', 0, 0, 1000, 1000)`,
		`INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, is_trashed, created_at, updated_at) VALUES ('child-1', 'dir-a', 'keep.txt', 'file', 'text/plain', 'doc', 12, 0, 1000, 1000)`,
		`INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, is_trashed, created_at, updated_at) VALUES ('child-2', 'dir-a', 'sub', 'folder', 'inode/directory', 'other', 0, 0, 1000, 1000)`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatalf("seed query failed: %v", err)
		}
	}

	mgr := NewManager(normalDB, nil, nil, NewAdapter(25, true, nil), nil)
	dirNode := &fuseDirNode{mgr: mgr, drive: "normal", nodeID: vfs.NormalRootID}
	if errno := dirNode.Rename(ctx, "dirA", dirNode, "emptyDirB", 0); errno != 0 {
		t.Fatalf("Rename errno=%v, want 0", errno)
	}

	var keptName string
	if err := db.QueryRowContext(ctx, `SELECT name FROM nodes WHERE id = 'dir-a'`).Scan(&keptName); err != nil {
		t.Fatalf("expected dir-a to survive with inode identity: %v", err)
	}
	if keptName != "emptyDirB" {
		t.Fatalf("expected dir-a name='emptyDirB', got %q", keptName)
	}
	var dstCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE id = 'dir-b'`).Scan(&dstCount); err != nil {
		t.Fatalf("count dir-b: %v", err)
	}
	if dstCount != 0 {
		t.Fatalf("expected dir-b deleted, got %d", dstCount)
	}
	var childCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE parent_id = 'dir-a' AND is_trashed = 0`).Scan(&childCount); err != nil {
		t.Fatalf("count children: %v", err)
	}
	if childCount != 2 {
		t.Fatalf("expected 2 surviving children under dir-a, got %d", childCount)
	}
}

func TestRenameOverMultipartFileCleansPartsAndBlobs(t *testing.T) {
	ctx := context.Background()
	normalDB, err := vfs.OpenNormalDB(ctx, filepath.Join(t.TempDir(), "normal_r01_mp.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = normalDB.Close() }()
	db := normalDB.DB()

	for _, q := range []string{
		`INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, dead_bytes, is_encrypted, created_at) VALUES ('bp1', 'file_part', 7, 2, 101, 100, 1, 0, 0, 1000)`,
		`INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, dead_bytes, is_encrypted, created_at) VALUES ('bp2', 'file_part', 7, 2, 102, 100, 1, 0, 0, 1000)`,
		`INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, dead_bytes, is_encrypted, created_at) VALUES ('b-thumb', 'thumb_pack', 7, 5, 103, 20, 1, 0, 0, 1000)`,
		`INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, dead_bytes, is_encrypted, created_at) VALUES ('b-new', 'individual', 7, 2, 200, 50, 1, 0, 0, 1001)`,
		`INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, part_group_id, thumb_blob_id, thumb_size, is_trashed, created_at, updated_at) VALUES ('dst-mp', 'root', 'big.iso', 'file', 'application/octet-stream', 'other', 200, 'grp-1', 'b-thumb', 20, 0, 1000, 1000)`,
		`INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, part_group_id, part_index, is_trashed, created_at, updated_at) VALUES ('part-1', 'root', 'big.iso.part1', 'file_part', 'application/octet-stream', 'other', 100, 'bp1', 'grp-1', 0, 0, 1000, 1000)`,
		`INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, part_group_id, part_index, is_trashed, created_at, updated_at) VALUES ('part-2', 'root', 'big.iso.part2', 'file_part', 'application/octet-stream', 'other', 100, 'bp2', 'grp-1', 1, 0, 1000, 1000)`,
		`INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at) VALUES ('src-new', 'root', 'new.iso', 'file', 'application/octet-stream', 'other', 50, 'b-new', 0, 1001, 1001)`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatalf("seed query failed: %v", err)
		}
	}

	deleted := make(chan int, 4)
	mgr := NewManager(normalDB, nil, nil, NewAdapter(25, true, nil), nil)
	mgr.SetWriteHooks(WriteHooks{
		DeleteMessages: func(_ context.Context, chID int64, msgIDs []int) error {
			for _, id := range msgIDs {
				deleted <- id
			}
			return nil
		},
	})

	dirNode := &fuseDirNode{mgr: mgr, drive: "normal", nodeID: vfs.NormalRootID}
	if errno := dirNode.Rename(ctx, "new.iso", dirNode, "big.iso", 0); errno != 0 {
		t.Fatalf("Rename errno=%v, want 0", errno)
	}

	var partRows, orphanBlobs int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE part_group_id = 'grp-1'`).Scan(&partRows); err != nil {
		t.Fatalf("count parts: %v", err)
	}
	if partRows != 0 {
		t.Fatalf("expected 0 remaining file_part rows, got %d", partRows)
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM blobs WHERE id IN ('bp1','bp2','b-thumb')`).Scan(&orphanBlobs); err != nil {
		t.Fatalf("count blobs: %v", err)
	}
	if orphanBlobs != 0 {
		t.Fatalf("expected 0 remaining old blobs, got %d", orphanBlobs)
	}
	got := map[int]bool{}
	for i := 0; i < 3; i++ {
		select {
		case id := <-deleted:
			got[id] = true
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for Telegram delete %d/3", i+1)
		}
	}
	if !got[101] || !got[102] || !got[103] {
		t.Fatalf("expected deleted msg IDs {101,102,103}, got %v", got)
	}
}

func TestCreateAndMkdirRejectCollisions(t *testing.T) {
	ctx := context.Background()
	normalDB, err := vfs.OpenNormalDB(ctx, filepath.Join(t.TempDir(), "normal_r01_create.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = normalDB.Close() }()
	db := normalDB.DB()

	for _, q := range []string{
		`INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, is_trashed, created_at, updated_at) VALUES ('f1', 'root', 'docs', 'folder', 'inode/directory', 'other', 0, 0, 1000, 1000)`,
		`INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, is_trashed, created_at, updated_at) VALUES ('z1', 'root', 'packed.txt', 'zip_entry', 'text/plain', 'doc', 10, 0, 1000, 1000)`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatalf("seed query failed: %v", err)
		}
	}

	mgr := NewManager(normalDB, nil, nil, NewAdapter(25, true, nil), nil)
	dirNode := &fuseDirNode{mgr: mgr, drive: "normal", nodeID: vfs.NormalRootID}
	var out fuse.EntryOut

	if _, _, _, errno := dirNode.Create(ctx, "docs", uint32(syscall.O_CREAT|syscall.O_WRONLY), 0o644, &out); errno != syscall.EISDIR {
		t.Fatalf("Create over folder errno=%v, want EISDIR", errno)
	}
	if _, _, _, errno := dirNode.Create(ctx, "packed.txt", uint32(syscall.O_CREAT|syscall.O_EXCL|syscall.O_WRONLY), 0o644, &out); errno != syscall.EEXIST {
		t.Fatalf("Create O_EXCL over zip_entry errno=%v, want EEXIST", errno)
	}
	if _, errno := dirNode.Mkdir(ctx, "docs", 0o755, &out); errno != syscall.EEXIST {
		t.Fatalf("Mkdir over existing folder errno=%v, want EEXIST", errno)
	}
}

func TestWriteBytesLockedOverflowAndGeometricGrowth(t *testing.T) {
	h := &fuseWriteHandle{drive: "normal"}
	if _, errno := h.writeBytesLocked([]byte("abc"), math.MaxInt64-1); errno != syscall.EFBIG {
		t.Fatalf("overflow offset errno=%v, want EFBIG", errno)
	}
	if _, errno := h.writeBytesLocked([]byte("abc"), -1); errno != syscall.EINVAL {
		t.Fatalf("negative offset errno=%v, want EINVAL", errno)
	}
	if _, errno := h.writeBytesLocked([]byte("a"), 0); errno != 0 {
		t.Fatalf("initial write errno=%v, want 0", errno)
	}
	firstCap := cap(h.ramBuf)
	if firstCap < 4096 {
		t.Fatalf("expected initial geometric cap >= 4096, got %d", firstCap)
	}
	if _, errno := h.writeBytesLocked([]byte("b"), 100); errno != 0 {
		t.Fatalf("second write errno=%v, want 0", errno)
	}
	if cap(h.ramBuf) != firstCap {
		t.Fatalf("expected cap to stay %d without realloc, got %d", firstCap, cap(h.ramBuf))
	}
	if _, errno := h.writeBytesLocked(make([]byte, 5000), 0); errno != 0 {
		t.Fatalf("grow write errno=%v, want 0", errno)
	}
	if cap(h.ramBuf) < firstCap*2 {
		t.Fatalf("expected doubled cap >= %d, got %d", firstCap*2, cap(h.ramBuf))
	}
}
