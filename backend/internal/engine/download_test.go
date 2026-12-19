package engine

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

type memBlobFetcher struct {
	blobs map[string][]byte
}

func (m *memBlobFetcher) FetchBlobRange(_ context.Context, blobID string, offset, length int64) ([]byte, error) {
	data, ok := m.blobs[blobID]
	if !ok {
		return nil, errors.New("blob not found")
	}
	if offset >= int64(len(data)) {
		return []byte{}, nil
	}
	end := offset + length
	if end > int64(len(data)) {
		end = int64(len(data))
	}
	return append([]byte{}, data[offset:end]...), nil
}

func TestReadNodeRangeVaultZipEntrySeek(t *testing.T) {
	ctx := context.Background()
	masterKey := make([]byte, crypto.VaultKeySize)
	_, _ = rand.Read(masterKey)

	// Build a synthetic volume containing a 200 KB STORE media entry preceded by 100 bytes header.
	plainEntry := make([]byte, 200*1024)
	_, _ = rand.Read(plainEntry)
	plainVol := append(bytes.Repeat([]byte{0xEE}, 100), plainEntry...)

	encReader, err := crypto.NewADVCEncryptReader(bytes.NewReader(plainVol), masterKey)
	if err != nil {
		t.Fatalf("NewADVCEncryptReader failed: %v", err)
	}
	encVol, err := io.ReadAll(encReader)
	if err != nil {
		t.Fatalf("ReadAll encrypted volume failed: %v", err)
	}

	blobID := "V1"
	fetcher := &memBlobFetcher{blobs: map[string][]byte{blobID: encVol}}
	node := vfs.Node{
		ID:            "ze-vid",
		NodeType:      "zip_entry",
		SizeBytes:     int64(len(plainEntry)),
		BlobID:        &blobID,
		ZipOffset:     100,
		ZipCompSize:   int64(len(plainEntry)),
		ZipCompMethod: int64(zip.Store),
	}

	// Seek right into the middle of the encrypted zip entry.
	got, err := ReadNodeRange(ctx, node, fetcher, masterKey, 75_000, 50_000)
	if err != nil {
		t.Fatalf("ReadNodeRange failed: %v", err)
	}
	if !bytes.Equal(got, plainEntry[75_000:125_000]) {
		t.Fatalf("vault zip entry seek bytes mismatch")
	}
}

func TestResumableDownloadDropAndResumeAt50Pct(t *testing.T) {
	ctx := context.Background()
	pool := NewRAMBudgetPoolWithSlots(16)
	totalSize := int64(4 * ChunkSize) // 2 MB (4 chunks)
	source := make([]byte, totalSize)
	_, _ = rand.Read(source)

	destPath := filepath.Join(t.TempDir(), "movie.mp4")

	// First attempt fails on chunk 2 (simulating network drop at 50%).
	flushed, err := RunResumableDownload(ctx, pool, 4, DownloadJob{
		ID:         "dl-1",
		DestPath:   destPath,
		TotalBytes: totalSize,
	}, func(_ context.Context, offset int64, length int) ([]byte, error) {
		if offset >= 2*ChunkSize {
			return nil, errors.New("simulated network drop")
		}
		return append([]byte{}, source[offset:offset+int64(length)]...), nil
	}, nil)
	if err == nil {
		t.Fatalf("expected error on simulated drop")
	}
	if flushed < 0 || flushed > 2*ChunkSize {
		t.Fatalf("expected valid flushed_bytes in [0, %d], got %d", 2*ChunkSize, flushed)
	}
	if pool.InUse() != 0 {
		t.Fatalf("expected 0 leaked slots after drop, got %d", pool.InUse())
	}

	// Second attempt resumes from exact flushed_bytes and completes cleanly.
	finalFlushed, err := RunResumableDownload(ctx, pool, 4, DownloadJob{
		ID:           "dl-1",
		DestPath:     destPath,
		TotalBytes:   totalSize,
		FlushedBytes: flushed,
	}, func(_ context.Context, offset int64, length int) ([]byte, error) {
		return append([]byte{}, source[offset:offset+int64(length)]...), nil
	}, nil)
	if err != nil {
		t.Fatalf("resume failed: %v", err)
	}
	if finalFlushed != totalSize {
		t.Fatalf("expected final flushed=%d, got %d", totalSize, finalFlushed)
	}

	gotBytes, err := os.ReadFile(destPath)
	if err != nil {
		t.Fatalf("read downloaded file failed: %v", err)
	}
	if !bytes.Equal(gotBytes, source) {
		t.Fatalf("resumed file content mismatch")
	}
}
