package vfs

import (
	"context"
	"path/filepath"
	"testing"
)

func TestR06_PermanentDeleteCollectsUnreferencedThumbBlob(t *testing.T) {
	ctx := context.Background()
	ndb, err := OpenNormalDB(ctx, filepath.Join(t.TempDir(), "r06_1.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	db := ndb.DB()

	_, err = db.ExecContext(ctx, `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, dead_bytes, is_encrypted, created_at) VALUES
  ('b-main', 'individual', 10, 20, 100, 1000, 1, 0, 1, 1),
  ('b-thumb', 'thumb_pack', 10, 30, 200, 50, 1, 0, 1, 1);
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, thumb_blob_id, is_trashed, created_at, updated_at)
VALUES ('n1', 'vault_root', 'photo.jpg', 'file', 'image/jpeg', 'photo', 1000, 'b-main', 'b-thumb', 1, 1, 1);`)
	if err != nil {
		t.Fatalf("seed db: %v", err)
	}

	res, err := PermanentDelete(ctx, db, []string{"n1"}, 30)
	if err != nil {
		t.Fatalf("PermanentDelete: %v", err)
	}
	if len(res.TelegramBlobsToDelete) != 2 {
		t.Fatalf("expected both main and thumb blobs queued for deletion, got %+v", res.TelegramBlobsToDelete)
	}
	var blobCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM blobs`).Scan(&blobCount); err != nil {
		t.Fatalf("count blobs: %v", err)
	}
	if blobCount != 0 {
		t.Fatalf("expected 0 blobs remaining, got %d", blobCount)
	}
}

func TestR06_DeadBytesClampedToVolumeSize(t *testing.T) {
	ctx := context.Background()
	ndb, err := OpenNormalDB(ctx, filepath.Join(t.TempDir(), "r06_2.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	db := ndb.DB()

	_, err = db.ExecContext(ctx, `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, dead_bytes, is_encrypted, created_at)
VALUES ('z1', 'zip_volume', 10, 20, 300, 100, 2, 80, 0, 1);
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, zip_comp_size, zip_offset, is_trashed, created_at, updated_at) VALUES
  ('e1', 'vault_root', 'a.txt', 'zip_entry', 'text/plain', 'doc', 50, 'z1', 50, 10, 1, 1, 1),
  ('e2', 'vault_root', 'b.txt', 'zip_entry', 'text/plain', 'doc', 50, 'z1', 50, 60, 0, 1, 1);`)
	if err != nil {
		t.Fatalf("seed db: %v", err)
	}

	if _, err := PermanentDelete(ctx, db, []string{"e1"}, 30); err != nil {
		t.Fatalf("PermanentDelete: %v", err)
	}
	var dead int64
	if err := db.QueryRowContext(ctx, `SELECT dead_bytes FROM blobs WHERE id = 'z1'`).Scan(&dead); err != nil {
		t.Fatalf("read dead_bytes: %v", err)
	}
	if dead != 100 {
		t.Fatalf("expected dead_bytes clamped to 100, got %d", dead)
	}
}
