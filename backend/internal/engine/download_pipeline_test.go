package engine

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRunResumableDownloadNoDeadlockWhenPoolSmallerThanWorkers(t *testing.T) {
	totalChunks := 6
	totalBytes := int64(totalChunks * ChunkSize)
	src := make([]byte, totalBytes)
	for i := range src {
		src[i] = byte(i % 251)
	}

	destPath := filepath.Join(t.TempDir(), "out.bin")
	pool := NewRAMBudgetPoolWithSlots(2)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	flushed, err := RunResumableDownload(
		ctx,
		pool,
		8, // workerCount=8 > pool.Capacity=2
		DownloadJob{ID: "dl-deadlock", DestPath: destPath, TotalBytes: totalBytes},
		func(_ context.Context, offset int64, length int) ([]byte, error) {
			if offset == 0 {
				time.Sleep(50 * time.Millisecond)
			}
			out := make([]byte, length)
			copy(out, src[offset:offset+int64(length)])
			return out, nil
		},
		nil,
	)
	if err != nil {
		t.Fatalf("RunResumableDownload failed: %v", err)
	}
	if flushed != totalBytes {
		t.Fatalf("flushed=%d want=%d", flushed, totalBytes)
	}
	got, err := os.ReadFile(destPath)
	if err != nil {
		t.Fatalf("read dest: %v", err)
	}
	if !bytes.Equal(got, src) {
		t.Fatalf("downloaded bytes mismatch")
	}
}
