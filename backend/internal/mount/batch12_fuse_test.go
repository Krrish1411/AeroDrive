//go:build linux && !android && (amd64 || arm64)

package mount

import (
	"bytes"
	"context"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/hanwen/go-fuse/v2/fuse"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func openTestNormalDB(t *testing.T) *vfs.NormalDB {
	t.Helper()
	ndb, err := vfs.OpenNormalDB(context.Background(), filepath.Join(t.TempDir(), "normal.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	t.Cleanup(func() { _ = ndb.Close() })
	return ndb
}

func TestFuseRenameOverwritePreservesMultiPartAndRespectsFlags(t *testing.T) {
	ctx := context.Background()
	ndb := openTestNormalDB(t)
	db := ndb.DB()
	now := time.Now().Unix()
	if _, err := db.ExecContext(ctx, `INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, blake3_hash, ref_count, created_at)
		VALUES ('b-src', 'individual', 1, 1, 1, 100, 'h1', 1, ?), ('b-dst', 'individual', 1, 1, 2, 50, 'h2', 1, ?)`, now, now); err != nil {
		t.Fatalf("insert blobs: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, part_index, part_group_id, is_trashed, created_at, updated_at)
		VALUES ('n-src', ?, 'src.bin', 'file', 'application/octet-stream', 'other', 100, 'b-src', 0, 'grp-1', 0, ?, ?),
		       ('n-dst', ?, 'dst.bin', 'file', 'application/octet-stream', 'other', 50, 'b-dst', 0, NULL, 0, ?, ?)`,
		vfs.NormalRootID, now, now, vfs.NormalRootID, now, now); err != nil {
		t.Fatalf("insert nodes: %v", err)
	}

	mgr := NewManager(ndb, nil, nil, nil, nil)
	dir := &fuseDirNode{mgr: mgr, drive: "normal", nodeID: vfs.NormalRootID}

	// M3-M14: RENAME_EXCHANGE returns EINVAL; RENAME_NOREPLACE returns EEXIST.
	if errno := dir.Rename(ctx, "src.bin", dir, "dst.bin", fuseRenameExchange); errno != syscall.EINVAL {
		t.Fatalf("M3-M14: RENAME_EXCHANGE got %v, want EINVAL", errno)
	}
	if errno := dir.Rename(ctx, "src.bin", dir, "dst.bin", fuseRenameNoReplace); errno != syscall.EEXIST {
		t.Fatalf("M3-M14: RENAME_NOREPLACE got %v, want EEXIST", errno)
	}

	// M-H13: overwrite preserves part_index & part_group_id.
	if errno := dir.Rename(ctx, "src.bin", dir, "dst.bin", 0); errno != 0 {
		t.Fatalf("M-H13: Rename overwrite got %v", errno)
	}
	var partIdx int
	var partGrp string
	if err := db.QueryRowContext(ctx, `SELECT COALESCE(part_index, -1), COALESCE(part_group_id, '') FROM nodes WHERE id = 'n-dst'`).Scan(&partIdx, &partGrp); err != nil {
		t.Fatalf("query n-dst: %v", err)
	}
	if partIdx != 0 || partGrp != "grp-1" {
		t.Fatalf("M-H13: got part_index=%d part_group_id=%q, want 0, grp-1", partIdx, partGrp)
	}
}

func TestFuseSpillRAMToTempPreservesBufferOnError(t *testing.T) {
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "does-not-exist"))
	h := &fuseWriteHandle{
		drive:  "normal",
		ramBuf: []byte("important-data"),
	}
	errno := h.spillRAMToTempLocked()
	if errno == 0 {
		t.Fatal("M2-H10: expected error when TMPDIR does not exist")
	}
	if !bytes.Equal(h.ramBuf, []byte("important-data")) {
		t.Fatalf("M2-H10: ramBuf was corrupted/cleared on spill failure: %q", h.ramBuf)
	}
}

func TestFuseCreateOExclAndAppendMode(t *testing.T) {
	ctx := context.Background()
	ndb := openTestNormalDB(t)
	db := ndb.DB()
	now := time.Now().Unix()
	if _, err := db.ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, is_trashed, created_at, updated_at)
		VALUES ('n-exist', ?, 'lock.txt', 'file', 'text/plain', 'doc', 42, 0, ?, ?)`, vfs.NormalRootID, now, now); err != nil {
		t.Fatalf("insert node: %v", err)
	}

	mgr := NewManager(ndb, nil, nil, nil, nil)
	dir := &fuseDirNode{mgr: mgr, drive: "normal", nodeID: vfs.NormalRootID}

	// M3-H10: O_CREAT|O_EXCL returns EEXIST on existing file.
	var out fuse.EntryOut
	if _, _, _, errno := dir.Create(ctx, "lock.txt", uint32(syscall.O_CREAT|syscall.O_EXCL), 0o644, &out); errno != syscall.EEXIST {
		t.Fatalf("M3-H10: Create O_EXCL got %v, want EEXIST", errno)
	}

	// M3-H11: appendMode overrides write offset to EOF.
	h := &fuseWriteHandle{
		mgr:        mgr,
		drive:      "normal",
		ramBuf:     []byte("hello "),
		appendMode: true,
	}
	if _, errno := h.Write(ctx, []byte("world"), 0); errno != 0 {
		t.Fatalf("M3-H11: Write errno=%v", errno)
	}
	if string(h.ramBuf) != "hello world" {
		t.Fatalf("M3-H11: got %q, want %q", string(h.ramBuf), "hello world")
	}
}

func TestFuseRootInoMatchNegativeReadAndLockedSetattr(t *testing.T) {
	ctx := context.Background()
	mgr := NewManager(nil, nil, nil, nil, nil)

	// M3-M15: Readdir inode for Normal Drive matches Lookup inode.
	root := &fuseRootNode{mgr: mgr}
	stream, errno := root.Readdir(ctx)
	if errno != 0 {
		t.Fatalf("Readdir errno=%v", errno)
	}
	entry, _ := stream.Next()
	wantIno := stableIno("normal", vfs.NormalRootID)
	if entry.Name != NormalMountDir || entry.Ino != wantIno {
		t.Fatalf("M3-M15: Readdir got name=%q ino=%d, want %q %d", entry.Name, entry.Ino, NormalMountDir, wantIno)
	}

	// M3-M16: negative Read offset returns EINVAL.
	fn := &fuseFileNode{mgr: mgr, drive: "normal", nodeID: "n1", size: 100}
	if _, errno := fn.Read(ctx, nil, make([]byte, 8), -1); errno != syscall.EINVAL {
		t.Fatalf("M3-M16: Read(-1) got %v, want EINVAL", errno)
	}

	// M2-M16: Setattr mtime on locked Vault returns EACCES and preserves old mtime.
	vfn := &fuseFileNode{mgr: mgr, drive: "vault", nodeID: "v1", size: 10, mtime: 123}
	var in fuse.SetAttrIn
	in.Valid = fuse.FATTR_MTIME
	in.Mtime = 999
	var out fuse.AttrOut
	if errno := vfn.Setattr(ctx, nil, &in, &out); errno != syscall.EACCES {
		t.Fatalf("M2-M16: locked Vault Setattr got %v, want EACCES", errno)
	}
	if vfn.mtime != 123 {
		t.Fatalf("M2-M16: mtime mutated on failed Setattr: got %d, want 123", vfn.mtime)
	}

	// M3-H38: Status() completes immediately even while m.mounting is true.
	mgr.mu.Lock()
	mgr.mounting = true
	mgr.mu.Unlock()
	done := make(chan struct{})
	go func() {
		_ = mgr.Status()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("M3-H38: Status() blocked while mounting")
	}
	mgr.mu.Lock()
	mgr.mounting = false
	mgr.mu.Unlock()
}
