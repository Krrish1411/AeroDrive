package engine

import (
	"bytes"
	"context"
	"crypto/rand"
	"io"
	"sync/atomic"
	"testing"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

type countingBlobFetcher struct {
	data       []byte
	fetchCount atomic.Int64
}

func (f *countingBlobFetcher) FetchBlobRange(_ context.Context, _ string, offset, length int64) ([]byte, error) {
	f.fetchCount.Add(1)
	if offset >= int64(len(f.data)) {
		return []byte{}, nil
	}
	end := min(int64(len(f.data)), offset+length)
	out := make([]byte, end-offset)
	copy(out, f.data[offset:end])
	return out, nil
}

func TestReadNodeRangeSingleFetchADVCHeader(t *testing.T) {
	ctx := context.Background()
	masterKey := make([]byte, crypto.VaultKeySize)
	_, _ = rand.Read(masterKey)
	plain := make([]byte, 600*1024)
	_, _ = rand.Read(plain)

	encReader, err := crypto.NewADVCEncryptReader(bytes.NewReader(plain), masterKey)
	if err != nil {
		t.Fatalf("NewADVCEncryptReader failed: %v", err)
	}
	cipherData, err := io.ReadAll(encReader)
	if err != nil {
		t.Fatalf("encrypt ReadAll failed: %v", err)
	}

	ClearVaultHeaderCache()
	fetcher := &countingBlobFetcher{data: cipherData}
	blobID := "1001:42"
	node := vfs.Node{
		ID:        "v-single-fetch",
		NodeType:  "file",
		SizeBytes: int64(len(plain)),
		BlobID:    &blobID,
	}

	wantLen := int64(448 * 1024)
	got, err := ReadNodeRange(ctx, node, fetcher, masterKey, 0, wantLen)
	if err != nil {
		t.Fatalf("ReadNodeRange failed: %v", err)
	}
	if !bytes.Equal(got, plain[:wantLen]) {
		t.Fatalf("decrypted bytes mismatch")
	}
	if n := fetcher.fetchCount.Load(); n != 1 {
		t.Fatalf("expected single Telegram fetch for header + first 448 KB block, got %d", n)
	}
}
