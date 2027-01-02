package vfs

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
)

func TestPermanentDeleteRollsBackOnCountError(t *testing.T) {
	ctx := context.Background()
	ndb, err := OpenNormalDB(ctx, filepath.Join(t.TempDir(), "trash_err.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	db := ndb.DB()

	if _, err := db.ExecContext(ctx, `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, dead_bytes, is_encrypted, created_at)
VALUES ('zv-1', 'zip_volume', 100, 2, 55, 1024, 2, 0, 0, 1000)`); err != nil {
		t.Fatalf("insert blob: %v", err)
	}
	if _, err := db.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, zip_offset, zip_comp_size, is_trashed, trashed_at, created_at, updated_at)
VALUES
  ('z-trashed', 'root', 'gone.txt', 'zip_entry', 'text/plain', 'doc', 512, 'zv-1', 0, 512, 1, 1000, 1000, 1000),
  ('z-live', 'root', 'keep.txt', 'zip_entry', 'text/plain', 'doc', 512, 'zv-1', 512, 512, 0, NULL, 1000, 1000)`); err != nil {
		t.Fatalf("insert nodes: %v", err)
	}

	orig := countNodesByBlobFn
	countNodesByBlobFn = func(_ context.Context, _ *sql.Tx, _ string) (int, error) {
		return 0, errors.New("simulated sqlite count failure")
	}
	defer func() { countNodesByBlobFn = orig }()

	res, err := PermanentDelete(ctx, db, []string{"z-trashed"}, 30)
	if err == nil {
		t.Fatalf("expected PermanentDelete to fail when COUNT(*) errors")
	}
	if len(res.TelegramBlobsToDelete) != 0 {
		t.Fatalf("expected empty TelegramBlobsToDelete on rollback, got %+v", res.TelegramBlobsToDelete)
	}

	var nodeCount, blobCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE id IN ('z-trashed', 'z-live')`).Scan(&nodeCount); err != nil {
		t.Fatalf("count nodes: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM blobs WHERE id = 'zv-1'`).Scan(&blobCount); err != nil {
		t.Fatalf("count blobs: %v", err)
	}
	if nodeCount != 2 || blobCount != 1 {
		t.Fatalf("expected rollback to preserve both nodes and blob, got nodes=%d blobs=%d", nodeCount, blobCount)
	}
}
