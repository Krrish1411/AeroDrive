package vfs

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestTrashAndRefCountDeduplicationSemantics(t *testing.T) {
	ctx := context.Background()
	ndb, err := OpenNormalDB(ctx, filepath.Join(t.TempDir(), "refcount.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB failed: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	db := ndb.DB()
	now := time.Now().Unix()

	// Insert shared individual blob B1 with ref_count = 2.
	_, err = db.ExecContext(ctx, `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, blake3_hash, ref_count, created_at)
VALUES ('B1', 'individual', 1001, 2, 555, 10000, 'hash-abc', 2, ?)`, now)
	if err != nil {
		t.Fatalf("insert blob failed: %v", err)
	}
	_, err = db.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at)
VALUES ('file-a', 'root', 'A.pdf', 'file', 'doc', 10000, 'B1', 0, ?, ?),
       ('file-b', 'root', 'B.pdf', 'file', 'doc', 10000, 'B1', 0, ?, ?)`, now, now, now, now)
	if err != nil {
		t.Fatalf("insert nodes failed: %v", err)
	}

	// 1. Move File A to Trash -> ref_count MUST stay 2.
	if n, err := MoveToTrash(ctx, db, []string{"file-a"}); err != nil || n != 1 {
		t.Fatalf("MoveToTrash failed: n=%d err=%v", n, err)
	}
	var refCount int
	if err := db.QueryRowContext(ctx, `SELECT ref_count FROM blobs WHERE id = 'B1'`).Scan(&refCount); err != nil {
		t.Fatalf("query ref_count failed: %v", err)
	}
	if refCount != 2 {
		t.Fatalf("expected ref_count=2 after soft delete, got %d", refCount)
	}

	// 2. Permanently delete File A -> ref_count becomes 1, B1 NOT queued for Telegram delete.
	res1, err := PermanentDelete(ctx, db, []string{"file-a"}, 30)
	if err != nil {
		t.Fatalf("PermanentDelete file-a failed: %v", err)
	}
	if res1.DeletedNodes != 1 || len(res1.TelegramBlobsToDelete) != 0 {
		t.Fatalf("unexpected res1: %+v", res1)
	}
	_ = db.QueryRowContext(ctx, `SELECT ref_count FROM blobs WHERE id = 'B1'`).Scan(&refCount)
	if refCount != 1 {
		t.Fatalf("expected ref_count=1 after deleting file-a, got %d", refCount)
	}
	if _, err := GetNode(ctx, db, "file-b"); err != nil {
		t.Fatalf("file-b should remain intact: %v", err)
	}

	// 3. Permanently delete File B -> ref_count becomes 0, B1 IS queued for Telegram delete.
	res2, err := PermanentDelete(ctx, db, []string{"file-b"}, 30)
	if err != nil {
		t.Fatalf("PermanentDelete file-b failed: %v", err)
	}
	if res2.DeletedNodes != 1 || len(res2.TelegramBlobsToDelete) != 1 || res2.TelegramBlobsToDelete[0].MessageID != 555 {
		t.Fatalf("expected B1 (msg 555) queued for Telegram delete, got %+v", res2)
	}
}

func TestZipEntryDeadBytesAndRepackAndStats(t *testing.T) {
	ctx := context.Background()
	ndb, err := OpenNormalDB(ctx, filepath.Join(t.TempDir(), "zip.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB failed: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	db := ndb.DB()
	now := time.Now().Unix()

	_, err = db.ExecContext(ctx, `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, dead_bytes, created_at)
VALUES ('Z1', 'zip_volume', 1001, 2, 777, 1000, 1, 0, ?)`, now)
	if err != nil {
		t.Fatalf("insert zip blob failed: %v", err)
	}
	_, err = db.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, category, size_bytes, blob_id, zip_offset, zip_comp_size, is_trashed, created_at, updated_at)
VALUES ('ze-1', 'root', 'one.jpg', 'zip_entry', 'photo', 400, 'Z1', 30, 400, 0, ?, ?),
       ('ze-2', 'root', 'two.jpg', 'zip_entry', 'photo', 600, 'Z1', 460, 600, 0, ?, ?)`, now, now, now, now)
	if err != nil {
		t.Fatalf("insert zip entries failed: %v", err)
	}

	res1, err := PermanentDelete(ctx, db, []string{"ze-1"}, 30)
	if err != nil {
		t.Fatalf("delete ze-1 failed: %v", err)
	}
	if len(res1.TelegramBlobsToDelete) != 0 || len(res1.RepackCandidates) != 1 {
		t.Fatalf("expected 1 repack candidate (40%% dead) and no TG delete, got %+v", res1)
	}

	stats, err := GetStorageStats(ctx, db)
	if err != nil {
		t.Fatalf("GetStorageStats failed: %v", err)
	}
	if stats.DeadBytes != 400 || stats.ByCategory["photo"] != 600 || stats.CountsByCategory["photo"] != 1 {
		t.Fatalf("unexpected stats: %+v", stats)
	}

	res2, err := PermanentDelete(ctx, db, []string{"ze-2"}, 30)
	if err != nil {
		t.Fatalf("delete ze-2 failed: %v", err)
	}
	if len(res2.TelegramBlobsToDelete) != 1 || res2.TelegramBlobsToDelete[0].BlobID != "Z1" {
		t.Fatalf("expected Z1 queued for TG delete at 100%% dead, got %+v", res2)
	}
}

func TestListRestoreAndPurgeExpiredTrash(t *testing.T) {
	ctx := context.Background()
	ndb, err := OpenNormalDB(ctx, filepath.Join(t.TempDir(), "ops.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB failed: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	db := ndb.DB()

	folder, err := CreateFolder(ctx, db, "f1", NormalRootID, "Vacation")
	if err != nil || folder.Name != "Vacation" {
		t.Fatalf("CreateFolder failed: %+v err=%v", folder, err)
	}
	newName := "Trips"
	renamed, err := RenameOrMoveNode(ctx, db, "f1", &newName, nil)
	if err != nil || renamed.Name != "Trips" {
		t.Fatalf("RenameOrMoveNode failed: %+v err=%v", renamed, err)
	}

	items, total, err := ListNodes(ctx, db, ListOptions{ParentID: NormalRootID, SearchQuery: "trip"})
	if err != nil || total != 1 || len(items) != 1 {
		t.Fatalf("ListNodes search failed: total=%d items=%v err=%v", total, items, err)
	}

	_, _ = MoveToTrash(ctx, db, []string{"f1"})
	if _, err := RestoreFromTrash(ctx, db, []string{"f1"}); err != nil {
		t.Fatalf("RestoreFromTrash failed: %v", err)
	}

	oldTime := time.Now().Unix() - 35*86400
	_, _ = db.ExecContext(ctx, `UPDATE nodes SET is_trashed = 1, trashed_at = ? WHERE id = 'f1'`, oldTime)
	purged, err := PurgeExpiredTrash(ctx, db, 30, 30)
	if err != nil || purged.DeletedNodes != 1 {
		t.Fatalf("PurgeExpiredTrash failed: %+v err=%v", purged, err)
	}
}

func TestEmptyZipVolumeDeletedDespiteHeaderOverhead(t *testing.T) {
	ctx := context.Background()
	ndb, err := OpenNormalDB(ctx, filepath.Join(t.TempDir(), "overhead.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB failed: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	db := ndb.DB()
	now := time.Now().Unix()

	// size_bytes=10000 includes 2000 bytes ZIP header/CD overhead (2 entries x 4000 = 8000).
	_, err = db.ExecContext(ctx, `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, dead_bytes, created_at)
VALUES ('Z-HDR', 'zip_volume', 1001, 2, 888, 10000, 1, 0, ?)`, now)
	if err != nil {
		t.Fatalf("insert volume blob failed: %v", err)
	}
	_, err = db.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, category, size_bytes, blob_id, zip_comp_size, is_trashed, created_at, updated_at)
VALUES ('zh-1', 'root', 'a.jpg', 'zip_entry', 'photo', 4000, 'Z-HDR', 4000, 0, ?, ?),
       ('zh-2', 'root', 'b.jpg', 'zip_entry', 'photo', 4000, 'Z-HDR', 4000, 0, ?, ?)`, now, now, now, now)
	if err != nil {
		t.Fatalf("insert entries failed: %v", err)
	}

	res, err := PermanentDelete(ctx, db, []string{"zh-1", "zh-2"}, 30)
	if err != nil {
		t.Fatalf("PermanentDelete failed: %v", err)
	}
	if len(res.TelegramBlobsToDelete) != 1 || res.TelegramBlobsToDelete[0].BlobID != "Z-HDR" {
		t.Fatalf("expected empty volume Z-HDR queued for TG delete despite header overhead, got %+v", res)
	}
	var cnt int
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM blobs WHERE id = 'Z-HDR'`).Scan(&cnt)
	if cnt != 0 {
		t.Fatalf("expected Z-HDR blob row deleted, got count=%d", cnt)
	}
}
