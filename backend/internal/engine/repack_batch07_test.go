package engine

import (
	"bytes"
	"context"
	"io"
	"path/filepath"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestRepackVolumeDedupsSharedZipOffset(t *testing.T) {
	ctx := context.Background()
	ndb, err := vfs.OpenNormalDB(ctx, filepath.Join(t.TempDir(), "repack_dedup.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	db := ndb.DB()

	sharedPayload := bytes.Repeat([]byte("A"), 200*1024)
	deadPayload := bytes.Repeat([]byte("D"), 200*1024)
	items := []UploadItem{
		&memUploadItem{rel: "shared.bin", data: sharedPayload},
		&memUploadItem{rel: "dead.bin", data: deadPayload},
	}

	var oldVolBytes []byte
	var oldEntries []ZipEntryMeta
	if err := StreamZipVolumes(ctx, items, 10*1024*1024, func(_ context.Context, _ int, r io.Reader, finalize func() ([]ZipEntryMeta, int64, error)) error {
		var rErr error
		oldVolBytes, rErr = io.ReadAll(r)
		if rErr != nil {
			return rErr
		}
		oldEntries, _, rErr = finalize()
		return rErr
	}); err != nil {
		t.Fatalf("StreamZipVolumes: %v", err)
	}

	now := time.Now().Unix()
	if _, err := db.ExecContext(ctx, `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, dead_bytes, is_encrypted, created_at)
VALUES ('VOL-DUP', 'zip_volume', 1001, 2, 400, ?, 3, 0, 0, ?)`, len(oldVolBytes), now); err != nil {
		t.Fatalf("insert blob: %v", err)
	}

	eShared, eDead := oldEntries[0], oldEntries[1]
	if _, err := db.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, category, size_bytes, blob_id, zip_offset, zip_comp_size, zip_comp_method, is_trashed, created_at, updated_at)
VALUES
  ('n-orig', 'root', 'shared.bin', 'zip_entry', 'other', ?, 'VOL-DUP', ?, ?, ?, 0, ?, ?),
  ('n-copy', 'root', 'shared (2).bin', 'zip_entry', 'other', ?, 'VOL-DUP', ?, ?, ?, 0, ?, ?),
  ('n-dead', 'root', 'dead.bin', 'zip_entry', 'other', ?, 'VOL-DUP', ?, ?, ?, 0, ?, ?)`,
		eShared.SizeBytes, eShared.DataOffset, eShared.CompSize, eShared.Method, now, now,
		eShared.SizeBytes, eShared.DataOffset, eShared.CompSize, eShared.Method, now, now,
		eDead.SizeBytes, eDead.DataOffset, eDead.CompSize, eDead.Method, now, now); err != nil {
		t.Fatalf("insert nodes: %v", err)
	}

	if _, err := vfs.PermanentDelete(ctx, db, []string{"n-dead"}, 30); err != nil {
		t.Fatalf("PermanentDelete n-dead: %v", err)
	}

	fetcher := &memBlobFetcher{blobs: map[string][]byte{"VOL-DUP": oldVolBytes}}
	var uploadedBytes int64
	res, err := RepackVolume(ctx, db, "VOL-DUP", fetcher, nil, func(_ context.Context, _ string, r io.Reader) (string, int64, int64, int64, error) {
		b, rErr := io.ReadAll(r)
		if rErr != nil {
			return "", 0, 0, 0, rErr
		}
		uploadedBytes = int64(len(b))
		fetcher.blobs["VOL-COMPACT"] = b
		return "VOL-COMPACT", 1001, 2, 401, nil
	})
	if err != nil {
		t.Fatalf("RepackVolume: %v", err)
	}

	// Must have streamed shared.bin only once (much smaller than 2x 200KB).
	if uploadedBytes >= int64(len(oldVolBytes)) {
		t.Fatalf("expected repacked volume smaller than old volume (%d >= %d)", uploadedBytes, len(oldVolBytes))
	}
	if res.ActiveEntries != 2 {
		t.Fatalf("ActiveEntries = %d, want 2", res.ActiveEntries)
	}

	var offOrig, offCopy int64
	var blobOrig, blobCopy string
	if err := db.QueryRowContext(ctx, `SELECT blob_id, zip_offset FROM nodes WHERE id = 'n-orig'`).Scan(&blobOrig, &offOrig); err != nil {
		t.Fatalf("query n-orig: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT blob_id, zip_offset FROM nodes WHERE id = 'n-copy'`).Scan(&blobCopy, &offCopy); err != nil {
		t.Fatalf("query n-copy: %v", err)
	}
	if blobOrig != "VOL-COMPACT" || blobCopy != "VOL-COMPACT" || offOrig != offCopy {
		t.Fatalf("expected both copies to share VOL-COMPACT offset, got orig=(%s,%d) copy=(%s,%d)", blobOrig, offOrig, blobCopy, offCopy)
	}

	var refCnt int
	if err := db.QueryRowContext(ctx, `SELECT ref_count FROM blobs WHERE id = 'VOL-COMPACT'`).Scan(&refCnt); err != nil {
		t.Fatalf("query ref_count: %v", err)
	}
	if refCnt != 2 {
		t.Fatalf("ref_count = %d, want 2", refCnt)
	}
}
