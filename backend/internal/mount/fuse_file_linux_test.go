//go:build linux && !android && (amd64 || arm64)

package mount

import (
	"bytes"
	"context"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"testing"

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
}
