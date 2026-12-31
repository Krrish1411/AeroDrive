package api

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestCopyNodeRecursiveIsolatesMultiPartGroup(t *testing.T) {
	ctx := context.Background()
	db, err := vfs.OpenNormalDB(ctx, filepath.Join(t.TempDir(), "normal.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	now := time.Now().Unix()
	sqlDB := db.DB()
	if _, err := sqlDB.ExecContext(ctx, `INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, created_at) VALUES ('B0', 'individual', 1, 2, 10, 100, 1, ?), ('B1', 'individual', 1, 2, 11, 50, 1, ?)`, now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := sqlDB.ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, part_index, part_group_id, is_trashed, created_at, updated_at) VALUES ('orig-0', 'root', 'big.mkv', 'file', 'video/x-matroska', 'video', 150, 'B0', 0, 'grp-orig', 0, ?, ?), ('orig-1', 'root', 'big.mkv.part1', 'file_part', 'application/octet-stream', 'other', 50, 'B1', 1, 'grp-orig', 0, ?, ?)`, now, now, now, now); err != nil {
		t.Fatal(err)
	}

	tx, err := sqlDB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	n, err := copyNodeRecursive(ctx, tx, "orig-0", "root", 0)
	if err != nil {
		_ = tx.Rollback()
		t.Fatalf("copyNodeRecursive failed: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("expected 1 primary copied node, got %d", n)
	}

	var distinctGroups int
	_ = sqlDB.QueryRowContext(ctx, `SELECT COUNT(DISTINCT part_group_id) FROM nodes WHERE part_group_id IS NOT NULL`).Scan(&distinctGroups)
	if distinctGroups != 2 {
		t.Fatalf("expected 2 distinct part_group_id values after copy, got %d", distinctGroups)
	}
	var rc0, rc1 int
	_ = sqlDB.QueryRowContext(ctx, `SELECT ref_count FROM blobs WHERE id = 'B0'`).Scan(&rc0)
	_ = sqlDB.QueryRowContext(ctx, `SELECT ref_count FROM blobs WHERE id = 'B1'`).Scan(&rc1)
	if rc0 != 2 || rc1 != 2 {
		t.Fatalf("expected ref_count=2 on both B0 and B1, got %d and %d", rc0, rc1)
	}

	// Permanently delete original; copy must survive with ref_count=1 on both blobs.
	res, err := vfs.PermanentDelete(ctx, sqlDB, []string{"orig-0"}, 50)
	if err != nil {
		t.Fatalf("PermanentDelete failed: %v", err)
	}
	if len(res.TelegramBlobsToDelete) != 0 {
		t.Fatalf("expected 0 Telegram blobs deleted while copy survives, got %+v", res.TelegramBlobsToDelete)
	}
	_ = sqlDB.QueryRowContext(ctx, `SELECT ref_count FROM blobs WHERE id = 'B0'`).Scan(&rc0)
	_ = sqlDB.QueryRowContext(ctx, `SELECT ref_count FROM blobs WHERE id = 'B1'`).Scan(&rc1)
	if rc0 != 1 || rc1 != 1 {
		t.Fatalf("expected survivor ref_count=1 on both B0 and B1, got %d and %d", rc0, rc1)
	}
}
