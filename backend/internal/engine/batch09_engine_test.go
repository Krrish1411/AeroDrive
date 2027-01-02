package engine

import (
	"bytes"
	"compress/flate"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestRunResumableDownloadTruncatesStaleDestination(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "file.bin")
	if err := os.WriteFile(dest, bytes.Repeat([]byte("X"), 4096), 0o600); err != nil {
		t.Fatalf("seed stale file: %v", err)
	}
	payload := []byte("fresh-content-only")
	pool := NewRAMBudgetPool(2 * 1024 * 1024)
	flushed, err := RunResumableDownloadInto(
		context.Background(),
		pool,
		2,
		DownloadJob{ID: "dl-trunc", DestPath: dest, TotalBytes: int64(len(payload)), FlushedBytes: 0},
		func(_ context.Context, off int64, dst []byte) (int, error) {
			return copy(dst, payload[off:]), nil
		},
		nil,
	)
	if err != nil {
		t.Fatalf("RunResumableDownloadInto: %v", err)
	}
	if flushed != int64(len(payload)) {
		t.Fatalf("flushed = %d, want %d", flushed, len(payload))
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("M-H16: stale trailing bytes left in file: got len=%d %q, want len=%d %q", len(got), string(got), len(payload), string(payload))
	}
}

func TestOpenDeflateStreamSequentialRead(t *testing.T) {
	plain := bytes.Repeat([]byte("AeroDrive DEFLATE sequential stream test!\n"), 500)
	var comp bytes.Buffer
	fw, err := flate.NewWriter(&comp, flate.DefaultCompression)
	if err != nil {
		t.Fatalf("flate.NewWriter: %v", err)
	}
	if _, err := fw.Write(plain); err != nil {
		t.Fatalf("fw.Write: %v", err)
	}
	_ = fw.Close()

	blobID := "b-deflate"
	node := vfs.Node{
		ID:            "n-deflate",
		NodeType:      "zip_entry",
		BlobID:        &blobID,
		SizeBytes:     int64(len(plain)),
		ZipOffset:     0,
		ZipCompSize:   int64(comp.Len()),
		ZipCompMethod: 8,
	}
	rc, err := OpenDeflateStream(context.Background(), node, &memBlobFetcher{blobs: map[string][]byte{blobID: comp.Bytes()}}, nil, 10)
	if err != nil {
		t.Fatalf("OpenDeflateStream: %v", err)
	}
	defer func() { _ = rc.Close() }()

	got, err := io.ReadAll(rc)
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	if !bytes.Equal(got, plain[10:]) {
		t.Fatalf("M2-H07: deflated stream mismatch len=%d vs %d", len(got), len(plain)-10)
	}
}

func TestStreamChunkCacheCancelsWithParentCtx(t *testing.T) {
	cache := NewStreamChunkCache(1024 * 1024)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := cache.GetOrFetch(ctx, "b-cancel", 0, false, func(fCtx context.Context) ([]byte, error) {
		return nil, fCtx.Err()
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("M-M05: expected context.Canceled propagated to fetchCtx, got %v", err)
	}
}
