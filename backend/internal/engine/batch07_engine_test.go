package engine

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestConcurrentDownloadsDoNotDeadlockOnSmallPool(t *testing.T) {
	pool := NewRAMBudgetPoolWithSlots(4)
	total := int64(ChunkSize * 6)
	fetch := func(ctx context.Context, off int64, dst []byte) (int, error) {
		// Slightly delay chunk 0 so out-of-order workers race ahead.
		if off == 0 {
			time.Sleep(15 * time.Millisecond)
		}
		for i := range dst {
			dst[i] = byte((off + int64(i)) % 251)
		}
		return len(dst), nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	dir := t.TempDir()
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			job := DownloadJob{
				ID:         fmt.Sprintf("dl-%d", idx),
				DestPath:   filepath.Join(dir, fmt.Sprintf("out-%d.bin", idx)),
				TotalBytes: total,
			}
			n, err := RunResumableDownloadInto(ctx, pool, 4, job, fetch, nil)
			if err != nil {
				errs[idx] = err
			} else if n != total {
				errs[idx] = fmt.Errorf("got %d bytes, want %d", n, total)
			}
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("download %d failed: %v", i, err)
		}
	}
}

func TestRepackFolderTreeDedupsAndReconcilesSharedZipEntries(t *testing.T) {
	ctx := context.Background()
	ndb, err := vfs.OpenNormalDB(ctx, filepath.Join(t.TempDir(), "b07_rf.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	db := ndb.DB()

	// Build a tiny zip blob payload with 1 stored entry ("hello world").
	payload := []byte("hello world!")
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	fw, _ := zw.CreateHeader(&zip.FileHeader{Name: "a.txt", Method: zip.Store})
	_, _ = fw.Write(payload)
	_ = zw.Close()
	zr, _ := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	off, _ := zr.File[0].DataOffset()

	// Shared source blob with 2 copies inside folder "f1" and 1 surviving copy outside in "root".
	_, _ = db.ExecContext(ctx, `INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, dead_bytes, is_encrypted, created_at) VALUES ('src-blob', 'zip_volume', 1, 2, 10, ?, 3, 0, 0, 1)`, int64(buf.Len()))
	_, _ = db.ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, is_trashed, created_at, updated_at) VALUES ('f1', ?, 'MyFolder', 'zip_folder', 'inode/directory', 'other', 0, 0, 1, 1)`, vfs.NormalRootID)
	for _, id := range []string{"copy-1", "copy-2"} {
		_, _ = db.ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, zip_offset, zip_comp_size, zip_comp_method, is_trashed, created_at, updated_at) VALUES (?, 'f1', ?, 'zip_entry', 'text/plain', 'doc', ?, 'src-blob', ?, ?, 0, 0, 1, 1)`, id, id+".txt", int64(len(payload)), off, int64(len(payload)))
	}
	_, _ = db.ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, zip_offset, zip_comp_size, zip_comp_method, is_trashed, created_at, updated_at) VALUES ('survivor', ?, 'keep.txt', 'zip_entry', 'text/plain', 'doc', ?, 'src-blob', ?, ?, 0, 0, 1, 1)`, vfs.NormalRootID, int64(len(payload)), off, int64(len(payload)))

	fetcher := &mpMemBlobFetcher{blobs: map[string][]byte{"src-blob": buf.Bytes()}}
	var committedZip bytes.Buffer
	commitVol := func(_ context.Context, _ string, r io.Reader) (string, int64, int64, int64, error) {
		committedZip.Reset()
		_, cErr := io.Copy(&committedZip, r)
		return "new-blob", 1, 2, 20, cErr
	}

	res, err := RepackFolderTree(ctx, db, "f1", "normal", fetcher, nil, commitVol, nil)
	if err != nil {
		t.Fatalf("RepackFolderTree: %v", err)
	}
	if res.ActiveEntries != 2 {
		t.Fatalf("expected 2 updated active entries, got %d", res.ActiveEntries)
	}
	// Verify uploaded zip contains only 1 deduped entry, not 2 copies.
	outZR, err := zip.NewReader(bytes.NewReader(committedZip.Bytes()), int64(committedZip.Len()))
	if err != nil || len(outZR.File) != 1 {
		t.Fatalf("expected 1 deduped zip entry in repacked archive, got %d (err=%v)", len(outZR.File), err)
	}
	// Verify src-blob ref_count == 1 (survivor) and dead_bytes == 0 because survivor still references the offset!
	var refCnt int
	var deadBytes int64
	_ = db.QueryRowContext(ctx, `SELECT ref_count, dead_bytes FROM blobs WHERE id = 'src-blob'`).Scan(&refCnt, &deadBytes)
	if refCnt != 1 || deadBytes != 0 {
		t.Fatalf("expected src-blob ref_count=1 dead_bytes=0, got ref=%d dead=%d", refCnt, deadBytes)
	}
}

func TestReadNodeRangeTruncatedDeflateReturnsError(t *testing.T) {
	var comp bytes.Buffer
	fw, _ := flate.NewWriter(&comp, flate.DefaultCompression)
	_, _ = fw.Write([]byte("short-data"))
	_ = fw.Close()

	blobID := "def-1"
	node := vfs.Node{
		ID:            "n-def",
		NodeType:      "zip_entry",
		BlobID:        &blobID,
		SizeBytes:     500, // deliberately larger than compressed payload
		ZipOffset:     0,
		ZipCompSize:   int64(comp.Len()),
		ZipCompMethod: int64(zip.Deflate),
	}
	fetcher := &mpMemBlobFetcher{blobs: map[string][]byte{blobID: comp.Bytes()}}
	if _, err := ReadNodeRange(context.Background(), node, fetcher, nil, 0, 500); err == nil {
		t.Fatalf("expected error on truncated deflate zip_entry read")
	}
	if _, err := OpenDeflateStream(context.Background(), node, fetcher, nil, 50); !errors.Is(err, io.EOF) && err == nil {
		t.Fatalf("expected error on OpenDeflateStream skip past truncated deflate stream")
	}
}

func TestStreamChunkCacheLeaderCancelDoesNotAbortWaiter(t *testing.T) {
	cache := NewStreamChunkCache(DefaultStreamCacheBytes)
	started := make(chan struct{})
	release := make(chan struct{})
	fetchFn := func(ctx context.Context) ([]byte, error) {
		close(started)
		select {
		case <-release:
			return []byte("chunk-ok"), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}

	ctxA, cancelA := context.WithCancel(context.Background())
	ctxB := context.Background()
	errA := make(chan error, 1)
	resB := make(chan []byte, 1)
	errB := make(chan error, 1)

	go func() {
		_, err := cache.GetOrFetch(ctxA, "b1", 0, false, fetchFn)
		errA <- err
	}()
	<-started
	go func() {
		data, err := cache.GetOrFetch(ctxB, "b1", 0, false, fetchFn)
		resB <- data
		errB <- err
	}()
	time.Sleep(15 * time.Millisecond)
	cancelA()
	if err := <-errA; !errors.Is(err, context.Canceled) {
		t.Fatalf("expected leader A canceled, got %v", err)
	}
	close(release)
	if err := <-errB; err != nil {
		t.Fatalf("expected waiter B to succeed after leader A cancelled, got %v", err)
	}
	if got := string(<-resB); got != "chunk-ok" {
		t.Fatalf("expected chunk-ok, got %q", got)
	}
}

func TestSanitizeZipEntryRelPathRejectsTraversal(t *testing.T) {
	for _, bad := range []string{"", "/etc/passwd", "../evil.txt", "a/../../b.txt", "C:/win.txt"} {
		if _, err := sanitizeZipEntryRelPath(bad); err == nil {
			t.Fatalf("expected %q rejected by sanitizeZipEntryRelPath", bad)
		}
	}
	if got, err := sanitizeZipEntryRelPath("docs/report.pdf"); err != nil || got != "docs/report.pdf" {
		t.Fatalf("expected docs/report.pdf allowed, got %q err=%v", got, err)
	}
}

func TestChunkedNodeReaderReturnsUnexpectedEOFOnShortRead(t *testing.T) {
	blobID := "short-1"
	node := vfs.Node{
		ID:        "n-short",
		NodeType:  "file",
		BlobID:    &blobID,
		SizeBytes: 100,
	}
	r := &chunkedNodeReader{
		ctx:     context.Background(),
		node:    node,
		fetcher: &mpMemBlobFetcher{blobs: map[string][]byte{blobID: {}}},
	}
	buf := make([]byte, 32)
	_, err := r.Read(buf)
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("expected io.ErrUnexpectedEOF on short repack read, got %v", err)
	}
}

func TestListRepackCandidatesExcludesZeroActiveFiles(t *testing.T) {
	ctx := context.Background()
	ndb, err := vfs.OpenNormalDB(ctx, filepath.Join(t.TempDir(), "b07_cand.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	_, _ = ndb.DB().ExecContext(ctx, `INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, dead_bytes, is_encrypted, created_at) VALUES ('dead-vol', 'zip_volume', 1, 2, 10, 1000, 1, 500, 0, 1)`)
	_, _ = ndb.DB().ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at) VALUES ('tr-1', ?, 'old.txt', 'zip_entry', 'text/plain', 'doc', 500, 'dead-vol', 1, 1, 1)`, vfs.NormalRootID)

	cands, err := ListRepackCandidates(ctx, ndb.DB(), 0)
	if err != nil {
		t.Fatalf("ListRepackCandidates: %v", err)
	}
	if len(cands) != 0 {
		t.Fatalf("expected 0 candidates when active_files==0, got %+v", cands)
	}
	_ = strings.TrimSpace("")
}
