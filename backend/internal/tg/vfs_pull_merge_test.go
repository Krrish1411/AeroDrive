package tg

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestPruneRemotelyDeletedNodesUsesLastPushTs(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()

	localDB, err := vfs.OpenNormalDB(ctx, filepath.Join(tmp, "local.db"))
	if err != nil {
		t.Fatalf("open local db: %v", err)
	}
	defer func() { _ = localDB.Close() }()

	remotePath := filepath.Join(tmp, "remote.db")
	remoteDB, err := vfs.OpenNormalDB(ctx, remotePath)
	if err != nil {
		t.Fatalf("open remote db: %v", err)
	}
	_, err = remoteDB.DB().ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, is_trashed, created_at, updated_at)
VALUES ('keep-1', 'root', 'keep.txt', 'file', 'text/plain', 'doc', 10, 0, 100, 1000)`)
	if err != nil {
		t.Fatalf("seed remote node: %v", err)
	}
	_, err = remoteDB.DB().ExecContext(ctx, `INSERT OR REPLACE INTO meta (key, value) VALUES ('last_push_ts', '2500')`)
	if err != nil {
		t.Fatalf("seed remote last_push_ts: %v", err)
	}
	_ = remoteDB.Close()

	_, err = localDB.DB().ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, is_trashed, trashed_at, created_at, updated_at)
VALUES
  ('keep-1', 'root', 'keep.txt', 'file', 'text/plain', 'doc', 10, 0, NULL, 100, 1000),
  ('newest-trashed', 'root', 'deleted-on-phone.txt', 'file', 'text/plain', 'doc', 10, 1, 2000, 100, 2000)`)
	if err != nil {
		t.Fatalf("seed local nodes: %v", err)
	}
	_, _ = localDB.DB().ExecContext(ctx, `INSERT OR REPLACE INTO meta (key, value) VALUES ('dirty_normal', '1')`)

	if _, err := restoreNormalSnapshot(ctx, localDB.DB(), remotePath); err != nil {
		t.Fatalf("restoreNormalSnapshot: %v", err)
	}

	var deletedCount, keepCount int
	_ = localDB.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE id = 'newest-trashed'`).Scan(&deletedCount)
	_ = localDB.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE id = 'keep-1'`).Scan(&keepCount)
	if deletedCount != 0 || keepCount != 1 {
		t.Fatalf("expected newest-trashed pruned (got %d) and keep-1 retained (got %d)", deletedCount, keepCount)
	}
}
