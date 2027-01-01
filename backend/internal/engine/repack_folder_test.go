package engine

import (
	"bytes"
	"context"
	"database/sql"
	"io"
	"path/filepath"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestRepackFolderTreeMixedAndEmpty(t *testing.T) {
	ctx := context.Background()
	ndb, err := vfs.OpenNormalDB(ctx, filepath.Join(t.TempDir(), "tree_repack.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB failed: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	db := ndb.DB()
	now := time.Now().Unix()

	// Seed an old zip_folder whose only zip_entry is trashed, plus a new loose file.
	oldZip := bytes.Repeat([]byte("Z"), 1024)
	looseData := bytes.Repeat([]byte("L"), 4096)
	_, _ = db.ExecContext(ctx, `INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, dead_bytes, is_encrypted, created_at) VALUES ('OLD-Z', 'zip_volume', 1001, 2, 600, ?, 1, 512, 0, ?)`, len(oldZip), now)
	_, _ = db.ExecContext(ctx, `INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, dead_bytes, is_encrypted, created_at) VALUES ('LOOSE-1', 'individual', 1001, 2, 601, ?, 1, 0, 0, ?)`, len(looseData), now)
	_, _ = db.ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at) VALUES ('zf-mix', 'root', 'Mix', 'zip_folder', 'other', ?, 'OLD-Z', 0, ?, ?)`, len(oldZip), now, now)
	_, _ = db.ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at) VALUES ('t-old', 'zf-mix', 'gone.txt', 'zip_entry', 'doc', 100, 'OLD-Z', 1, ?, ?)`, now, now)
	_, _ = db.ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at) VALUES ('f-new', 'zf-mix', 'new.bin', 'file', 'other', ?, 'LOOSE-1', 0, ?, ?)`, len(looseData), now, now)

	fetcher := &memBlobFetcher{blobs: map[string][]byte{"OLD-Z": oldZip, "LOOSE-1": looseData}}
	res, err := RepackFolderTree(ctx, db, "zf-mix", "normal", fetcher, nil, func(_ context.Context, _ string, r io.Reader) (string, int64, int64, int64, error) {
		b, rErr := io.ReadAll(r)
		fetcher.blobs["NEW-Z"] = b
		return "NEW-Z", 1001, 2, 602, rErr
	}, nil, RepackOptions{PurgeTrashed: true})
	if err != nil {
		t.Fatalf("RepackFolderTree mixed failed: %v", err)
	}
	if res.ActiveEntries != 1 || res.NewBlobID != "NEW-Z" || len(res.OldTelegramRefs) != 2 {
		t.Fatalf("unexpected mixed repack result: %+v", res)
	}
	n, _ := vfs.GetNode(ctx, db, "f-new")
	got, err := ReadNodeRange(ctx, n, fetcher, nil, 0, n.SizeBytes)
	if err != nil || !bytes.Equal(got, looseData) {
		t.Fatalf("repacked loose file mismatch: err=%v", err)
	}

	// Now trash the sole remaining file and repack -> downgrades to empty folder cleanly.
	_, _ = db.ExecContext(ctx, `UPDATE nodes SET is_trashed = 1 WHERE id = 'f-new'`)
	emptyRes, err := RepackFolderTree(ctx, db, "zf-mix", "normal", fetcher, nil, nil, nil, RepackOptions{PurgeTrashed: true})
	if err != nil {
		t.Fatalf("RepackFolderTree empty failed: %v", err)
	}
	if emptyRes.ActiveEntries != 0 || len(emptyRes.OldTelegramRefs) != 1 {
		t.Fatalf("unexpected empty repack result: %+v", emptyRes)
	}
	var nt string
	var bNull sql.NullString
	_ = db.QueryRowContext(ctx, `SELECT node_type, blob_id FROM nodes WHERE id = 'zf-mix'`).Scan(&nt, &bNull)
	if nt != "folder" || bNull.Valid {
		t.Fatalf("expected downgraded empty folder, got type=%s blob=%v", nt, bNull)
	}
}
