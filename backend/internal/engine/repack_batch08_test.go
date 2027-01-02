package engine

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestRepackFolderTreePreservesMultiPartFolder(t *testing.T) {
	ctx := context.Background()
	ndb, err := vfs.OpenNormalDB(ctx, filepath.Join(t.TempDir(), "b08_mp_folder.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	db := ndb.DB()
	now := time.Now().Unix()

	if _, err := db.ExecContext(ctx, `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, dead_bytes, is_encrypted, created_at)
VALUES ('ZIP-MP', 'zip_volume', 1001, 2, 500, 4096, 1, 0, 0, ?)`, now); err != nil {
		t.Fatalf("insert blob: %v", err)
	}
	if _, err := db.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, part_group_id, is_trashed, created_at, updated_at)
VALUES
  ('zf-mp', 'root', 'mixed-bundle', 'zip_folder', 'application/zip', 'other', 4096, 'ZIP-MP', NULL, 0, ?, ?),
  ('mp-big', 'zf-mp', 'huge.iso', 'file', 'application/octet-stream', 'other', 5000, 'ZIP-MP', 'pg-99', 0, ?, ?)`,
		now, now, now, now); err != nil {
		t.Fatalf("seed nodes: %v", err)
	}

	res, err := RepackFolderTree(ctx, db, "zf-mp", "normal", &memBlobFetcher{}, nil, nil, nil)
	if err != nil {
		t.Fatalf("RepackFolderTree: %v", err)
	}
	if res.ActiveEntries != 0 {
		t.Fatalf("expected ActiveEntries=0, got %d", res.ActiveEntries)
	}
	var nodeType string
	if err := db.QueryRowContext(ctx, `SELECT node_type FROM nodes WHERE id = 'zf-mp'`).Scan(&nodeType); err != nil {
		t.Fatalf("query node_type: %v", err)
	}
	if nodeType != "zip_folder" {
		t.Fatalf("M2-H15: expected zip_folder preserved when active multipart file exists, got %q", nodeType)
	}
}

func TestRepackFolderTreeAccumulatesDeadBytesAndChecksErrors(t *testing.T) {
	ctx := context.Background()
	ndb, err := vfs.OpenNormalDB(ctx, filepath.Join(t.TempDir(), "b08_deadbytes.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	db := ndb.DB()

	payload := bytes.Repeat([]byte("Z"), 64*1024)
	var otherVol []byte
	var otherEntries []ZipEntryMeta
	if err := StreamZipVolumes(ctx, []UploadItem{&memUploadItem{rel: "moved.bin", data: payload}}, 10*1024*1024,
		func(_ context.Context, _ int, r io.Reader, finalize func() ([]ZipEntryMeta, int64, error)) error {
			var rErr error
			otherVol, rErr = io.ReadAll(r)
			if rErr != nil {
				return rErr
			}
			otherEntries, _, rErr = finalize()
			return rErr
		}); err != nil {
		t.Fatalf("StreamZipVolumes: %v", err)
	}
	now := time.Now().Unix()
	e := otherEntries[0]
	if _, err := db.ExecContext(ctx, `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, dead_bytes, is_encrypted, created_at)
VALUES ('OTHER-VOL', 'zip_volume', 1001, 2, 600, ?, 2, 0, 0, ?)`, len(otherVol), now); err != nil {
		t.Fatalf("insert OTHER-VOL: %v", err)
	}
	if _, err := db.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, category, size_bytes, blob_id, zip_offset, zip_comp_size, zip_comp_method, is_trashed, created_at, updated_at)
VALUES
  ('target-dir', 'root', 'target', 'folder', 'other', 0, NULL, 0, 0, 0, 0, ?, ?),
  ('stay-node', 'root', 'stay.bin', 'zip_entry', 'other', ?, 'OTHER-VOL', ?, ?, ?, 0, ?, ?),
  ('move-node', 'target-dir', 'moved.bin', 'zip_entry', 'other', ?, 'OTHER-VOL', ?, ?, ?, 0, ?, ?)`,
		now, now,
		e.SizeBytes, e.DataOffset+1024, e.CompSize, e.Method, now, now,
		e.SizeBytes, e.DataOffset, e.CompSize, e.Method, now, now); err != nil {
		t.Fatalf("seed nodes: %v", err)
	}

	fetcher := &memBlobFetcher{blobs: map[string][]byte{"OTHER-VOL": otherVol}}
	if _, err := RepackFolderTree(ctx, db, "target-dir", "normal", fetcher, nil,
		func(_ context.Context, _ string, r io.Reader) (string, int64, int64, int64, error) {
			b, rErr := io.ReadAll(r)
			if rErr != nil {
				return "", 0, 0, 0, rErr
			}
			fetcher.blobs["NEW-VOL"] = b
			return "NEW-VOL", 1001, 2, 601, nil
		}, nil); err != nil {
		t.Fatalf("RepackFolderTree: %v", err)
	}

	var deadBytes int64
	if err := db.QueryRowContext(ctx, `SELECT dead_bytes FROM blobs WHERE id = 'OTHER-VOL'`).Scan(&deadBytes); err != nil {
		t.Fatalf("query dead_bytes: %v", err)
	}
	if deadBytes <= 0 {
		t.Fatalf("M-M14: expected OTHER-VOL dead_bytes > 0 after moving entry out, got %d", deadBytes)
	}
}

func TestRangeReaderOverflowClampAndLRUEviction(t *testing.T) {
	// M-M30: start + math.MaxInt64 would wrap negative without overflow-safe subtraction.
	blobID := "b-ovf"
	data := []byte("hello world")
	node := vfs.Node{ID: "n-ovf", NodeType: "file", BlobID: &blobID, SizeBytes: int64(len(data))}
	got, err := ReadNodeRange(context.Background(), node, &memBlobFetcher{blobs: map[string][]byte{blobID: data}}, nil, 5, math.MaxInt64)
	if err != nil {
		t.Fatalf("ReadNodeRange overflow clamp failed: %v", err)
	}
	if string(got) != " world" {
		t.Fatalf("got %q, want %q", string(got), " world")
	}

	// M2-M09: verify LRU eviction keeps recently used key in vaultHeaderCache.
	ClearVaultHeaderCache()
	for i := 0; i < maxVaultHeaderCacheEntries; i++ {
		cacheADVCHeader(fmt.Sprintf("h-%d", i), crypto.ADVCHeader{})
	}
	// Touch h-0 so h-1 becomes LRU.
	vaultHeaderMu.Lock()
	touchVaultHeaderLRULocked("h-0")
	vaultHeaderMu.Unlock()
	cacheADVCHeader("h-new", crypto.ADVCHeader{})
	vaultHeaderMu.Lock()
	_, hasH0 := vaultHeaderCache["h-0"]
	_, hasH1 := vaultHeaderCache["h-1"]
	vaultHeaderMu.Unlock()
	if !hasH0 || hasH1 {
		t.Fatalf("M2-M09: expected h-0 kept and h-1 evicted, got hasH0=%v hasH1=%v", hasH0, hasH1)
	}
	ClearVaultHeaderCache()
	InvalidateMultiPartCache("pg-missing")
}
