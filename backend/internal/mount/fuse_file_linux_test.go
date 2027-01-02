//go:build linux && !android && (amd64 || arm64)

package mount

import (
	"bytes"
	"context"
	"io"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/hanwen/go-fuse/v2/fuse"
	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

type mockRangeFetcher struct {
	blobs map[string][]byte
	calls atomic.Int64
}

func (m *mockRangeFetcher) FetchBlobRange(_ context.Context, blobID string, offset, length int64) ([]byte, error) {
	m.calls.Add(1)
	raw, ok := m.blobs[blobID]
	if !ok || offset >= int64(len(raw)) {
		return []byte{}, nil
	}
	end := offset + length
	if end > int64(len(raw)) {
		end = int64(len(raw))
	}
	out := make([]byte, end-offset)
	copy(out, raw[offset:end])
	return out, nil
}

func TestFuseDirNodeReaddirAndFileRead(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	normalDB, err := vfs.OpenNormalDB(ctx, filepath.Join(dir, "normal_vfs.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = normalDB.Close() }()

	plain := []byte("hello pure-go fuse range read payload")
	_, err = normalDB.DB().ExecContext(ctx, `INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, dead_bytes, is_encrypted, created_at) VALUES ('b-norm', 'individual', 1, 2, 3, ?, 1, 0, 0, 1)`, len(plain))
	if err != nil {
		t.Fatalf("insert normal blob: %v", err)
	}
	_, err = normalDB.DB().ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at) VALUES ('n-file', 'root', 'hello.txt', 'file', 'text/plain', 'doc', ?, 'b-norm', 0, 1, 1)`, len(plain))
	if err != nil {
		t.Fatalf("insert normal node: %v", err)
	}
	if _, err = vfs.CreateFolder(ctx, normalDB.DB(), "n-dir", vfs.NormalRootID, "docs"); err != nil {
		t.Fatalf("CreateFolder: %v", err)
	}

	vaultDB := vfs.NewVaultDB(filepath.Join(dir, "vault_vfs.vdb"))
	_, _, mk, err := crypto.CreateVaultHeader("StrongPass#2026")
	if err != nil {
		t.Fatalf("CreateVaultHeader: %v", err)
	}
	defer clear(mk)
	if err := vaultDB.Unlock(ctx, mk); err != nil {
		t.Fatalf("vaultDB.Unlock: %v", err)
	}
	defer func() { _ = vaultDB.Lock() }()

	vaultPlain := []byte("secret vault fuse plaintext bytes!!")
	encReader, err := crypto.NewADVCEncryptReader(bytes.NewReader(vaultPlain), mk)
	if err != nil {
		t.Fatalf("NewADVCEncryptReader: %v", err)
	}
	var encBuf bytes.Buffer
	if _, err := encBuf.ReadFrom(encReader); err != nil {
		t.Fatalf("encrypt ADVC: %v", err)
	}
	vdb, err := vaultDB.DB()
	if err != nil {
		t.Fatalf("vaultDB.DB: %v", err)
	}
	_, err = vdb.ExecContext(ctx, `INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, dead_bytes, is_encrypted, created_at) VALUES ('b-vault', 'vault_volume', 1, 2, 4, ?, 1, 0, 1, 1)`, encBuf.Len())
	if err != nil {
		t.Fatalf("insert vault blob: %v", err)
	}
	_, err = vdb.ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at) VALUES ('v-file', 'vault_root', 'secret.txt', 'file', 'text/plain', 'doc', ?, 'b-vault', 0, 1, 1)`, len(vaultPlain))
	if err != nil {
		t.Fatalf("insert vault node: %v", err)
	}

	holder := crypto.NewVaultKeyHolder(0, func(string) { _ = vaultDB.Lock() })
	if err := holder.Unlock(mk); err != nil {
		t.Fatalf("holder.Unlock: %v", err)
	}
	cache := NewIdleFreeingLRUCache(8, 0, 0)
	defer cache.Close()
	fetcher := &mockRangeFetcher{blobs: map[string][]byte{"b-norm": plain, "b-vault": encBuf.Bytes()}}
	mgr := NewManager(normalDB, vaultDB, holder, NewAdapter(25, true, nil), cache)
	mgr.SetBlobFetcher(fetcher)

	// Readdir must succeed using node_type column (not kind).
	dirNode := &fuseDirNode{mgr: mgr, drive: "normal", nodeID: vfs.NormalRootID}
	stream, errno := dirNode.Readdir(ctx)
	if errno != 0 {
		t.Fatalf("Readdir errno=%v", errno)
	}
	seen := map[string]uint32{}
	for stream.HasNext() {
		ent, e := stream.Next()
		if e != 0 {
			t.Fatalf("stream.Next errno=%v", e)
		}
		seen[ent.Name] = ent.Mode
	}
	if seen["docs"] != syscall.S_IFDIR || seen["hello.txt"] != syscall.S_IFREG {
		t.Fatalf("unexpected Readdir entries: %+v", seen)
	}

	// Normal file Read + LRU cache hit verification.
	fNode := &fuseFileNode{mgr: mgr, drive: "normal", nodeID: "n-file", size: uint64(len(plain))}
	buf := make([]byte, 16)
	res, errno := fNode.Read(ctx, nil, buf, 6)
	if errno != 0 {
		t.Fatalf("normal Read errno=%v", errno)
	}
	got, _ := res.Bytes(buf)
	if !bytes.Equal(got, plain[6:22]) {
		t.Fatalf("normal Read got %q want %q", got, plain[6:22])
	}
	if _, errno = fNode.Read(ctx, nil, buf, 6); errno != 0 || fetcher.calls.Load() != 1 {
		t.Fatalf("expected LRU cache hit (1 fetch), got calls=%d errno=%v", fetcher.calls.Load(), errno)
	}

	// Vault Open/Read unlocked -> FOPEN_DIRECT_IO + decrypted plaintext.
	vNode := &fuseFileNode{mgr: mgr, drive: "vault", nodeID: "v-file", size: uint64(len(vaultPlain))}
	_, flags, errno := vNode.Open(ctx, 0)
	if errno != 0 || flags&fuse.FOPEN_DIRECT_IO == 0 {
		t.Fatalf("vault Open expected FOPEN_DIRECT_IO, flags=%d errno=%v", flags, errno)
	}
	vBuf := make([]byte, len(vaultPlain))
	vRes, errno := vNode.Read(ctx, nil, vBuf, 0)
	if errno != 0 {
		t.Fatalf("vault Read unlocked errno=%v", errno)
	}
	vGot, _ := vRes.Bytes(vBuf)
	if !bytes.Equal(vGot, vaultPlain) {
		t.Fatalf("vault Read got %q want %q", vGot, vaultPlain)
	}

	// Vault locked -> EACCES on both Open and Read.
	holder.Lock("test")
	if _, _, errno = vNode.Open(ctx, 0); errno != syscall.EACCES {
		t.Fatalf("vault Open locked expected EACCES, got %v", errno)
	}
	if _, errno = vNode.Read(ctx, nil, vBuf, 0); errno != syscall.EACCES {
		t.Fatalf("vault Read locked expected EACCES, got %v", errno)
	}

	// zip_folder with nested folder and legacy '/' zip_entry must browse cleanly.
	_, err = normalDB.DB().ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at) VALUES ('zf-1', 'root', 'MyBackup', 'zip_folder', 'application/zip', 'archive', ?, 'b-norm', 0, 1, 1)`, len(plain))
	if err != nil {
		t.Fatalf("insert zip_folder: %v", err)
	}
	_, err = normalDB.DB().ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at) VALUES ('zf-sub', 'zf-1', 'nested', 'folder', 'inode/directory', 'other', 0, NULL, 0, 1, 1)`)
	if err != nil {
		t.Fatalf("insert nested folder: %v", err)
	}
	_, err = normalDB.DB().ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, zip_offset, zip_comp_size, zip_comp_method, is_trashed, created_at, updated_at) VALUES ('zf-legacy', 'zf-1', 'OldDir/legacy.txt', 'zip_entry', 'text/plain', 'doc', ?, 'b-norm', 0, ?, 0, 0, 1, 1)`, len(plain), len(plain))
	if err != nil {
		t.Fatalf("insert legacy zip_entry: %v", err)
	}
	zDir := &fuseDirNode{mgr: mgr, drive: "normal", nodeID: "zf-1"}
	zStream, zErrno := zDir.Readdir(ctx)
	if zErrno != 0 {
		t.Fatalf("zip_folder Readdir errno=%v", zErrno)
	}
	zSeen := map[string]uint32{}
	for zStream.HasNext() {
		ent, e := zStream.Next()
		if e != 0 {
			t.Fatalf("zip_folder stream.Next errno=%v", e)
		}
		zSeen[ent.Name] = ent.Mode
	}
	if zSeen["nested"] != syscall.S_IFDIR || zSeen["legacy.txt"] != syscall.S_IFREG {
		t.Fatalf("unexpected zip_folder entries: %+v", zSeen)
	}
	zFile := &fuseFileNode{mgr: mgr, drive: "normal", nodeID: "zf-legacy", size: uint64(len(plain))}
	zBuf := make([]byte, 5)
	zRes, zReadErr := zFile.Read(ctx, nil, zBuf, 0)
	if zReadErr != 0 {
		t.Fatalf("zip_entry Read errno=%v", zReadErr)
	}
	zGot, _ := zRes.Bytes(zBuf)
	if !bytes.Equal(zGot, plain[:5]) {
		t.Fatalf("zip_entry Read got %q want %q", zGot, plain[:5])
	}
}

func TestFuseExistingFileWriteTruncateAndTimestamps(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	normalDB, err := vfs.OpenNormalDB(ctx, filepath.Join(dir, "normal_edit.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = normalDB.Close() }()

	_, err = normalDB.DB().ExecContext(ctx, `INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, dead_bytes, is_encrypted, created_at) VALUES ('b-orig', 'individual', 1, 2, 3, 5, 1, 0, 0, 1700000000)`)
	if err != nil {
		t.Fatalf("insert blob: %v", err)
	}
	_, err = normalDB.DB().ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at) VALUES ('n-edit', 'root', 'note.txt', 'file', 'text/plain', 'doc', 5, 'b-orig', 0, 1700000000, 1700000000)`)
	if err != nil {
		t.Fatalf("insert node: %v", err)
	}

	cache := NewIdleFreeingLRUCache(8, 0, 0)
	defer cache.Close()
	cache.Put("normal:n-edit:0:5", []byte("hello"), false)

	var committed []byte
	mgr := NewManager(normalDB, nil, nil, NewAdapter(25, true, nil), cache)
	mgr.SetWriteHooks(WriteHooks{
		CommitVolume: func(_ context.Context, _ string, r io.Reader) (string, int64, int64, int64, error) {
			committed, err = io.ReadAll(r)
			return "b-new", 1, 2, 9, err
		},
	})

	fNode := &fuseFileNode{mgr: mgr, drive: "normal", nodeID: "n-edit", size: 5, mtime: 1700000000}
	var attrOut fuse.AttrOut
	if errno := fNode.Getattr(ctx, nil, &attrOut); errno != 0 {
		t.Fatalf("Getattr errno=%v", errno)
	}
	if attrOut.Mtime != 1700000000 || attrOut.Atime != 1700000000 || attrOut.Ctime != 1700000000 || attrOut.Blocks != 1 {
		t.Fatalf("unexpected timestamps/blocks: %+v", attrOut.Attr)
	}

	fh, flags, errno := fNode.Open(ctx, uint32(syscall.O_WRONLY|syscall.O_TRUNC))
	if errno != 0 || flags&fuse.FOPEN_DIRECT_IO == 0 {
		t.Fatalf("Open(O_WRONLY|O_TRUNC) failed: flags=%d errno=%v", flags, errno)
	}
	wfh, ok := fh.(*fuseWriteHandle)
	if !ok {
		t.Fatalf("expected *fuseWriteHandle, got %T", fh)
	}
	updated := []byte("updated fuse content!")
	if _, errno := wfh.Write(ctx, updated, 0); errno != 0 {
		t.Fatalf("Write errno=%v", errno)
	}
	if errno := wfh.Flush(ctx); errno != 0 {
		t.Fatalf("Flush errno=%v", errno)
	}
	if !bytes.Equal(committed, updated) {
		t.Fatalf("committed %q want %q", committed, updated)
	}
	fNode.mu.RLock()
	gotSize := fNode.size
	fNode.mu.RUnlock()
	if gotSize != uint64(len(updated)) {
		t.Fatalf("fuseFileNode.size = %d, want %d", gotSize, len(updated))
	}
	if _, hit := cache.Get("normal:n-edit:0:5"); hit {
		t.Fatalf("expected stale cache entry to be invalidated after commit")
	}
}

func TestFuseNoDuplicateRowsOnRepeatedSave(t *testing.T) {
	ctx := context.Background()
	normalDB, err := vfs.OpenNormalDB(ctx, filepath.Join(t.TempDir(), "normal.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = normalDB.Close() }()
	db := normalDB.DB()
	now := time.Now().Unix()

	if _, err := upsertFuseUploadedNode(ctx, db, "n-1", vfs.NormalRootID, "doc.pdf", "application/pdf", "doc", "b-1", "individual", 1, 0, 10, 128, "hash-a", 0, now); err != nil {
		t.Fatalf("first upsert: %v", err)
	}
	if _, err := upsertFuseUploadedNode(ctx, db, "n-2", vfs.NormalRootID, "doc.pdf", "application/pdf", "doc", "b-2", "individual", 1, 0, 11, 140, "hash-b", 0, now+1); err != nil {
		t.Fatalf("second upsert: %v", err)
	}
	if _, _, hit, err := commitFuseDedupInPlace(ctx, db, "n-3", vfs.NormalRootID, "doc.pdf", "application/pdf", "doc", "hash-b"); err != nil || !hit {
		t.Fatalf("dedup commit hit=%v err=%v", hit, err)
	}
	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE parent_id = ? AND name = 'doc.pdf' AND is_trashed = 0`, vfs.NormalRootID).Scan(&count); err != nil {
		t.Fatalf("count query: %v", err)
	}
	if count != 1 {
		t.Fatalf("expected exactly 1 active row for doc.pdf, got %d", count)
	}
}
