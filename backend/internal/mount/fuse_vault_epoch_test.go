//go:build linux && !android && (amd64 || arm64)

package mount

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"testing"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

type hookRangeFetcher struct {
	blobs   map[string][]byte
	onFetch func()
	fired   atomic.Bool
}

func (h *hookRangeFetcher) FetchBlobRange(_ context.Context, blobID string, offset, length int64) ([]byte, error) {
	if h.onFetch != nil && h.fired.CompareAndSwap(false, true) {
		h.onFetch()
	}
	raw, ok := h.blobs[blobID]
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

func TestFuseVaultReadRejectsPostLockCacheInsert(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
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

	vaultPlain := []byte("top-secret vault plaintext must not cache after epoch bump")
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
	_, err = vdb.ExecContext(ctx, `INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, dead_bytes, is_encrypted, created_at) VALUES ('b-vault-epoch', 'vault_volume', 1, 2, 4, ?, 1, 0, 1, 1)`, encBuf.Len())
	if err != nil {
		t.Fatalf("insert vault blob: %v", err)
	}
	_, err = vdb.ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at) VALUES ('v-file', 'vault_root', 'secret.txt', 'file', 'text/plain', 'doc', ?, 'b-vault-epoch', 0, 1, 1)`, len(vaultPlain))
	if err != nil {
		t.Fatalf("insert vault node: %v", err)
	}

	holder := crypto.NewVaultKeyHolder(0, func(string) { _ = vaultDB.Lock() })
	if err := holder.Unlock(mk); err != nil {
		t.Fatalf("holder.Unlock: %v", err)
	}
	cache := NewIdleFreeingLRUCache(8, 0, 0)
	defer cache.Close()

	var epoch atomic.Uint64
	fetcher := &hookRangeFetcher{
		blobs: map[string][]byte{"b-vault-epoch": encBuf.Bytes()},
		onFetch: func() {
			epoch.Add(1)
		},
	}
	mgr := NewManager(nil, vaultDB, holder, NewAdapter(25, true, nil), cache)
	mgr.SetVaultEpochFn(func() uint64 { return epoch.Load() })
	mgr.SetBlobFetcher(fetcher)

	vNode := &fuseFileNode{mgr: mgr, drive: "vault", nodeID: "v-file", size: uint64(len(vaultPlain))}
	dest := make([]byte, len(vaultPlain))
	res, errno := vNode.Read(ctx, nil, dest, 0)
	if errno != syscall.EACCES {
		t.Fatalf("expected EACCES on post-epoch Vault read, got %v (res=%v)", errno, res)
	}
	cacheKey := fmt.Sprintf("vault:v-file:0:%d", len(dest))
	if _, ok := cache.Get(cacheKey); ok {
		t.Fatalf("expected cache miss for %s after epoch bump", cacheKey)
	}
	for i, b := range dest {
		if b != 0 {
			t.Fatalf("expected zeroed caller dest buffer at byte %d, got %d", i, b)
		}
	}
}
