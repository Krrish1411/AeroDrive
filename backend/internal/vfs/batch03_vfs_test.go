package vfs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestPermanentDeleteZipEntryCopiesCountsDeadBytesOnce(t *testing.T) {
	ctx := context.Background()
	ndb, err := OpenNormalDB(ctx, filepath.Join(t.TempDir(), "normal.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	db := ndb.DB()
	now := time.Now().Unix()

	_, err = db.ExecContext(ctx, `INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, dead_bytes, is_encrypted, created_at) VALUES ('vol-1', 'zip_volume', 1, 2, 3, 200, 1, 0, 0, ?)`, now)
	if err != nil {
		t.Fatalf("insert blob: %v", err)
	}
	// 3 copies sharing zip_offset=100 (100 bytes compressed) + 1 live entry keeping volume alive.
	for i := 1; i <= 3; i++ {
		_, err = db.ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, size_bytes, blob_id, zip_offset, zip_comp_size, is_trashed, created_at, updated_at) VALUES (?, 'root', ?, 'zip_entry', 100, 'vol-1', 100, 100, 1, ?, ?)`,
			fmt.Sprintf("copy-%d", i), fmt.Sprintf("copy-%d.bin", i), now, now)
		if err != nil {
			t.Fatalf("insert copy: %v", err)
		}
	}
	_, err = db.ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, size_bytes, blob_id, zip_offset, zip_comp_size, is_trashed, created_at, updated_at) VALUES ('live-1', 'root', 'live.bin', 'zip_entry', 100, 'vol-1', 200, 100, 0, ?, ?)`, now, now)
	if err != nil {
		t.Fatalf("insert live: %v", err)
	}

	res, err := PermanentDelete(ctx, db, []string{"copy-1", "copy-2", "copy-3"}, 30)
	if err != nil {
		t.Fatalf("PermanentDelete: %v", err)
	}
	var deadBytes int64
	_ = db.QueryRowContext(ctx, `SELECT dead_bytes FROM blobs WHERE id = 'vol-1'`).Scan(&deadBytes)
	if deadBytes != 100 {
		t.Fatalf("M-H16 regression: expected dead_bytes=100, got %d", deadBytes)
	}
	if len(res.RepackCandidates) != 1 || res.RepackCandidates[0].DeadPct > 100.0 || res.RepackCandidates[0].ActiveFiles != 1 {
		t.Fatalf("M2-M25 regression: unexpected repack candidates: %+v", res.RepackCandidates)
	}
}

func TestRestoreFromTrashDeduplicatesSameNamedBatch(t *testing.T) {
	ctx := context.Background()
	ndb, err := OpenNormalDB(ctx, filepath.Join(t.TempDir(), "normal.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	db := ndb.DB()
	now := time.Now().Unix()
	for _, id := range []string{"f1", "f2"} {
		_, err = db.ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, is_trashed, trashed_at, created_at, updated_at) VALUES (?, 'root', 'report.pdf', 'file', 1, ?, ?, ?)`, id, now, now, now)
		if err != nil {
			t.Fatalf("insert %s: %v", id, err)
		}
	}
	if _, err := RestoreFromTrash(ctx, db, []string{"f1", "f2"}); err != nil {
		t.Fatalf("RestoreFromTrash: %v", err)
	}
	var n1, n2 string
	_ = db.QueryRowContext(ctx, `SELECT name FROM nodes WHERE id = 'f1'`).Scan(&n1)
	_ = db.QueryRowContext(ctx, `SELECT name FROM nodes WHERE id = 'f2'`).Scan(&n2)
	if n1 == n2 {
		t.Fatalf("M2-H14 regression: batch restore left duplicate sibling names %q and %q", n1, n2)
	}
}

func TestExpandDescendantsLargeBatchOver1000(t *testing.T) {
	ctx := context.Background()
	ndb, err := OpenNormalDB(ctx, filepath.Join(t.TempDir(), "normal.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	db := ndb.DB()
	now := time.Now().Unix()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("BeginTx: %v", err)
	}
	roots := make([]string, 0, 1050)
	for i := 0; i < 1050; i++ {
		id := fmt.Sprintf("n-%d", i)
		roots = append(roots, id)
		if _, err := tx.ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, is_trashed, trashed_at, created_at, updated_at) VALUES (?, 'root', ?, 'file', 1, ?, ?, ?)`, id, id, now-40*86400, now, now); err != nil {
			t.Fatalf("insert: %v", err)
		}
	}
	got, err := expandDescendants(ctx, tx, roots)
	_ = tx.Rollback()
	if err != nil {
		t.Fatalf("M2-H33 regression: expandDescendants failed for 1050 items: %v", err)
	}
	if len(got) != 1050 {
		t.Fatalf("expected 1050 ids, got %d", len(got))
	}
}

func TestRenameOrMoveRejectsTrashedAndRecomputesMimeCategory(t *testing.T) {
	ctx := context.Background()
	ndb, err := OpenNormalDB(ctx, filepath.Join(t.TempDir(), "normal.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	db := ndb.DB()
	now := time.Now().Unix()

	_, _ = db.ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, is_trashed, trashed_at, created_at, updated_at) VALUES ('t1', 'root', 'old.txt', 'file', 'text/plain', 'doc', 1, ?, ?, ?)`, now, now, now)
	newName := "new.pdf"
	if _, err := RenameOrMoveNode(ctx, db, "t1", &newName, nil); !errors.Is(err, ErrNodeTrashed) {
		t.Fatalf("M3-H15 regression: expected ErrNodeTrashed, got %v", err)
	}

	_, _ = db.ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, is_trashed, created_at, updated_at) VALUES ('a1', 'root', 'notes.bin', 'file', 'application/octet-stream', 'other', 0, ?, ?)`, now, now)
	renamed, err := RenameOrMoveNode(ctx, db, "a1", &newName, nil)
	if err != nil {
		t.Fatalf("RenameOrMoveNode: %v", err)
	}
	if renamed.Category != "doc" || renamed.MimeType != "application/pdf" {
		t.Fatalf("M3-L12 regression: expected category=doc mime=application/pdf, got %s / %s", renamed.Category, renamed.MimeType)
	}
}

func TestListNodesUnicodeSearchAndPathAndLocalDBCompat(t *testing.T) {
	ctx := context.Background()
	ndb, err := OpenNormalDB(ctx, filepath.Join(t.TempDir(), "normal.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	db := ndb.DB()
	now := time.Now().Unix()
	_, _ = db.ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, is_trashed, created_at, updated_at) VALUES ('d1', 'root', 'Docs', 'folder', 0, ?, ?)`, now, now)
	_, _ = db.ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, is_trashed, created_at, updated_at) VALUES ('u1', 'd1', 'ÜBER.txt', 'file', 0, ?, ?)`, now, now)

	items, total, err := ListNodes(ctx, db, ListOptions{SearchQuery: "über"})
	if err != nil {
		t.Fatalf("ListNodes unicode: %v", err)
	}
	if total != 1 || len(items) != 1 || items[0].Name != "ÜBER.txt" {
		t.Fatalf("M2-M21 regression: expected 1 match for 'über', got total=%d items=%+v", total, items)
	}
	if items[0].Path != "/Docs" {
		t.Fatalf("M2-L15 regression: expected Path '/Docs', got %q", items[0].Path)
	}

	// M-L02: future user_version rejected BEFORE applying DDL.
	futurePath := filepath.Join(t.TempDir(), "future.db")
	fdb, err := sql.Open("sqlite", futurePath)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	_, _ = fdb.Exec(`PRAGMA user_version = 99`)
	_ = fdb.Close()
	if _, err := OpenLocalDB(ctx, futurePath); !errors.Is(err, ErrVFSVersionTooNew) {
		t.Fatalf("M-L02 regression: expected ErrVFSVersionTooNew, got %v", err)
	}
}

func TestPermanentDeleteClearsThumbBlobRefAndPurgeExpiredTrashAtomic(t *testing.T) {
	ctx := context.Background()
	ndb, err := OpenNormalDB(ctx, filepath.Join(t.TempDir(), "normal.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	db := ndb.DB()
	now := time.Now().Unix()

	_, _ = db.ExecContext(ctx, `INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, dead_bytes, is_encrypted, created_at) VALUES ('b-thumb', 'individual', 1, 2, 3, 100, 1, 0, 0, ?)`, now)
	_, _ = db.ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, blob_id, is_trashed, created_at, updated_at) VALUES ('n-src', 'root', 'a.jpg', 'file', 'b-thumb', 0, ?, ?)`, now, now)
	_, _ = db.ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, thumb_blob_id, is_trashed, created_at, updated_at) VALUES ('n-ref', 'root', 'b.jpg', 'file', 'b-thumb', 0, ?, ?)`, now, now)

	if _, err := PermanentDelete(ctx, db, []string{"n-src"}, 30); err != nil {
		t.Fatalf("M2-M03 regression: PermanentDelete failed with FK error: %v", err)
	}
	var thumbID sql.NullString
	_ = db.QueryRowContext(ctx, `SELECT thumb_blob_id FROM nodes WHERE id = 'n-ref'`).Scan(&thumbID)
	if thumbID.Valid {
		t.Fatalf("expected thumb_blob_id cleared, got %q", thumbID.String)
	}

	// M2-H30: PurgeExpiredTrash skips live nodes.
	_, _ = db.ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, is_trashed, trashed_at, created_at, updated_at) VALUES ('exp-1', 'root', 'old.txt', 'file', 1, ?, ?, ?)`, now-40*86400, now, now)
	_, _ = db.ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, is_trashed, trashed_at, created_at, updated_at) VALUES ('live-keep', 'root', 'keep.txt', 'file', 0, NULL, ?, ?)`, now, now)
	res, err := PurgeExpiredTrash(ctx, db, 30, 30)
	if err != nil || res.DeletedNodes != 1 {
		t.Fatalf("M2-H30 regression: expected 1 expired node purged, got %+v err=%v", res, err)
	}
	var keepExists int
	_ = db.QueryRowContext(ctx, `SELECT COUNT(1) FROM nodes WHERE id = 'live-keep'`).Scan(&keepExists)
	if keepExists != 1 {
		t.Fatal("expected live node to survive PurgeExpiredTrash")
	}
}
