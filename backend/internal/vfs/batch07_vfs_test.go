package vfs

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPermanentDeleteZipFolderCleansOrphanBlob(t *testing.T) {
	ctx := context.Background()
	ndb, err := OpenNormalDB(ctx, filepath.Join(t.TempDir(), "b07_mh01.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	db := ndb.DB()
	now := time.Now().Unix()

	if _, err := db.ExecContext(ctx, `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, dead_bytes, is_encrypted, created_at)
VALUES ('ZIP-ORPHAN', 'zip_volume', 1001, 2, 701, 4096, 1, 0, 0, ?)`, now); err != nil {
		t.Fatalf("insert blob: %v", err)
	}
	if _, err := db.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at)
VALUES ('zf-1', 'root', 'empty-bundle', 'zip_folder', 'inode/directory', 'other', 4096, 'ZIP-ORPHAN', 0, ?, ?)`, now, now); err != nil {
		t.Fatalf("insert zip_folder: %v", err)
	}

	res, err := PermanentDelete(ctx, db, []string{"zf-1"}, 30)
	if err != nil {
		t.Fatalf("PermanentDelete: %v", err)
	}
	if len(res.TelegramBlobsToDelete) != 1 || res.TelegramBlobsToDelete[0].BlobID != "ZIP-ORPHAN" {
		t.Fatalf("expected ZIP-ORPHAN queued for Telegram delete, got %+v", res.TelegramBlobsToDelete)
	}
	var cnt int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM blobs WHERE id = 'ZIP-ORPHAN'`).Scan(&cnt); err != nil {
		t.Fatalf("count blob: %v", err)
	}
	if cnt != 0 {
		t.Fatalf("expected orphan blob row deleted, got count=%d", cnt)
	}
}

func TestRenameOrMoveNodeRejectsZipFolderTarget(t *testing.T) {
	ctx := context.Background()
	ndb, err := OpenNormalDB(ctx, filepath.Join(t.TempDir(), "b07_m2h01.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	db := ndb.DB()
	now := time.Now().Unix()

	if _, err := db.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, is_trashed, created_at, updated_at)
VALUES
  ('zf-target', 'root', 'archive-vol', 'zip_folder', 'inode/directory', 'other', 1024, 0, ?, ?),
  ('f-1', 'root', 'doc.txt', 'file', 'text/plain', 'doc', 10, 0, ?, ?)`, now, now, now, now); err != nil {
		t.Fatalf("seed nodes: %v", err)
	}

	target := "zf-target"
	if _, err := RenameOrMoveNode(ctx, db, "f-1", nil, &target); err == nil {
		t.Fatal("expected error when moving file into zip_folder, got nil")
	}
}

func TestSanitizeNodeNameHardening(t *testing.T) {
	rejected := []string{
		"", ".", "..", "a/b", "a\\b",
		"bad<name>.txt", "bad:name", "bad*?", "bad|pipe", "bad\"quote",
		"CON", "con.txt", "PRN", "aux.log", "NUL", "COM1", "com9.dat", "LPT1", "lpt9.bin",
		"...", "   ",
	}
	for _, raw := range rejected {
		if got, err := SanitizeNodeName(raw); err == nil {
			t.Errorf("SanitizeNodeName(%q) = %q, want error", raw, got)
		}
	}

	// Trailing dots/spaces trimmed, bidi controls stripped, NFD -> NFC normalized.
	got, err := SanitizeNodeName("cafe\u0301\u202E.txt.  ")
	if err != nil {
		t.Fatalf("SanitizeNodeName valid NFC/bidi failed: %v", err)
	}
	if got != "caf\u00e9.txt" {
		t.Fatalf("got %q, want %q", got, "caf\u00e9.txt")
	}
}

func TestRestoreAndExpandDeleteDedupSiblings(t *testing.T) {
	ctx := context.Background()
	ndb, err := OpenNormalDB(ctx, filepath.Join(t.TempDir(), "b07_dedup.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	db := ndb.DB()
	now := time.Now().Unix()

	if _, err := db.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, is_trashed, trashed_at, created_at, updated_at)
VALUES
  ('live-root', 'root', 'report.pdf', 'file', 'application/pdf', 'doc', 100, 0, NULL, ?, ?),
  ('trashed-dup', 'root', 'report.pdf', 'file', 'application/pdf', 'doc', 100, 1, ?, ?, ?)`, now, now, now, now, now); err != nil {
		t.Fatalf("seed nodes: %v", err)
	}

	if _, err := RestoreFromTrash(ctx, db, []string{"trashed-dup"}); err != nil {
		t.Fatalf("RestoreFromTrash: %v", err)
	}
	var restoredName string
	if err := db.QueryRowContext(ctx, `SELECT name FROM nodes WHERE id = 'trashed-dup'`).Scan(&restoredName); err != nil {
		t.Fatalf("query restored name: %v", err)
	}
	if restoredName != "report (2).pdf" {
		t.Fatalf("restoredName = %q, want %q", restoredName, "report (2).pdf")
	}

	// Trashed folder with a restored child colliding at root.
	if _, err := db.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, is_trashed, trashed_at, created_at, updated_at)
VALUES
  ('tf-1', 'root', 'old-folder', 'folder', 'inode/directory', 'other', 0, 1, ?, ?, ?),
  ('child-live', 'tf-1', 'report.pdf', 'file', 'application/pdf', 'doc', 100, 0, NULL, ?, ?)`, now, now, now, now, now); err != nil {
		t.Fatalf("seed trashed folder: %v", err)
	}
	if _, err := PermanentDelete(ctx, db, []string{"tf-1"}, 30); err != nil {
		t.Fatalf("PermanentDelete tf-1: %v", err)
	}
	var rescuedName, rescuedParent string
	if err := db.QueryRowContext(ctx, `SELECT name, parent_id FROM nodes WHERE id = 'child-live'`).Scan(&rescuedName, &rescuedParent); err != nil {
		t.Fatalf("query rescued child: %v", err)
	}
	if rescuedParent != NormalRootID || rescuedName != "report (3).pdf" {
		t.Fatalf("rescued = (%q, %q), want (%q, %q)", rescuedParent, rescuedName, NormalRootID, "report (3).pdf")
	}
}

func TestGetStorageStatsExcludesSyntheticRootAndRepairFileParts(t *testing.T) {
	ctx := context.Background()
	ndb, err := OpenNormalDB(ctx, filepath.Join(t.TempDir(), "b07_stats_repair.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	db := ndb.DB()
	now := time.Now().Unix()

	stats, err := GetStorageStats(ctx, db)
	if err != nil {
		t.Fatalf("GetStorageStats: %v", err)
	}
	if stats.TotalFolders != 0 {
		t.Fatalf("TotalFolders = %d on empty drive, want 0", stats.TotalFolders)
	}

	if _, err := db.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, part_group_id, part_index, is_trashed, created_at, updated_at)
VALUES
  ('mp-main', 'missing-parent', 'big.bin', 'file', 'application/octet-stream', 'other', 1000, 'pg-1', 0, 0, ?, ?),
  ('mp-p1', 'missing-parent', 'big.bin.part1', 'file_part', 'application/octet-stream', 'other', 500, 'pg-1', 1, 0, ?, ?)`, now, now, now, now); err != nil {
		t.Fatalf("seed multipart orphan: %v", err)
	}
	repaired, err := RepairOrphanAndCycleNodes(ctx, db)
	if err != nil {
		t.Fatalf("RepairOrphanAndCycleNodes: %v", err)
	}
	if repaired == 0 {
		t.Fatal("expected repaired > 0")
	}
	var pMain, pPart string
	_ = db.QueryRowContext(ctx, `SELECT parent_id FROM nodes WHERE id = 'mp-main'`).Scan(&pMain)
	_ = db.QueryRowContext(ctx, `SELECT parent_id FROM nodes WHERE id = 'mp-p1'`).Scan(&pPart)
	if pMain != NormalRootID || pPart != NormalRootID {
		t.Fatalf("expected both parent_ids=%q, got main=%q part=%q", NormalRootID, pMain, pPart)
	}
}

func TestBackupDBBeforeMigrationStreamsAtomic(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "b07_mig.db")
	ndb, err := OpenNormalDB(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = ndb.Close() }()

	if err := backupDBBeforeMigration(ctx, ndb.DB(), 1); err != nil {
		t.Fatalf("backupDBBeforeMigration: %v", err)
	}
	matches, err := filepath.Glob(dbPath + ".pre-v1-*.bak")
	if err != nil || len(matches) == 0 {
		t.Fatalf("expected timestamped backup matching %s.pre-v1-*.bak, got matches=%v err=%v", dbPath, matches, err)
	}
	info, err := os.Stat(matches[0])
	if err != nil {
		t.Fatalf("expected backup file %s: %v", matches[0], err)
	}
	if info.Size() == 0 {
		t.Fatalf("expected non-empty backup file %s", matches[0])
	}
}
