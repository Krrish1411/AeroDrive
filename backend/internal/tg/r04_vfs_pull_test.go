package tg

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestR04_DetectNodeMergeConflictsValidJSON(t *testing.T) {
	ctx := context.Background()
	ndb, err := vfs.OpenNormalDB(ctx, filepath.Join(t.TempDir(), "r04_1.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	db := ndb.DB()

	// Create src schema in temp DB by attaching :memory: as src.
	if _, err := db.ExecContext(ctx, `ATTACH DATABASE ':memory:' AS src`); err != nil {
		t.Fatalf("attach src: %v", err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE src.nodes AS SELECT * FROM main.nodes WHERE 0`); err != nil {
		t.Fatalf("create src.nodes: %v", err)
	}

	weirdLocal := "doc\"with\\quotes\nline2"
	weirdRemote := "doc'remote\t\x01end"
	if _, err := db.ExecContext(ctx, `INSERT INTO main.nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, is_trashed, created_at, updated_at) VALUES ('n1', 'vault_root', ?, 'file', 'text/plain', 'doc', 10, 0, 100, 200)`, weirdLocal); err != nil {
		t.Fatalf("insert local: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO src.nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, is_trashed, created_at, updated_at) VALUES ('n1', 'vault_root', ?, 'file', 'text/plain', 'doc', 10, 0, 100, 200)`, weirdRemote); err != nil {
		t.Fatalf("insert remote: %v", err)
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin tx: %v", err)
	}
	defer tx.Rollback()

	conflicts, err := detectNodeMergeConflicts(ctx, tx, true)
	if err != nil {
		t.Fatalf("detectNodeMergeConflicts: %v", err)
	}
	if len(conflicts) != 1 {
		t.Fatalf("expected 1 conflict, got %d", len(conflicts))
	}
	var lObj, rObj map[string]any
	if err := json.Unmarshal([]byte(conflicts[0].Local.PayloadJSON), &lObj); err != nil {
		t.Fatalf("invalid local JSON: %v (%s)", err, conflicts[0].Local.PayloadJSON)
	}
	if err := json.Unmarshal([]byte(conflicts[0].Remote.PayloadJSON), &rObj); err != nil {
		t.Fatalf("invalid remote JSON: %v (%s)", err, conflicts[0].Remote.PayloadJSON)
	}
	if lObj["name"] != weirdLocal || rObj["name"] != weirdRemote {
		t.Fatalf("unexpected names: local=%q remote=%q", lObj["name"], rObj["name"])
	}
}

func TestR04_PruneDirtyTrashPreservesUnsyncedRows(t *testing.T) {
	ctx := context.Background()
	ndb, err := vfs.OpenNormalDB(ctx, filepath.Join(t.TempDir(), "r04_2.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	db := ndb.DB()

	if _, err := db.ExecContext(ctx, `ATTACH DATABASE ':memory:' AS src`); err != nil {
		t.Fatalf("attach src: %v", err)
	}
	for _, tbl := range []string{"nodes", "blobs", "node_props", "meta"} {
		if _, err := db.ExecContext(ctx, `CREATE TABLE src.`+tbl+` AS SELECT * FROM main.`+tbl+` WHERE 0`); err != nil {
			t.Fatalf("create src.%s: %v", tbl, err)
		}
	}
	_, _ = db.ExecContext(ctx, `INSERT OR REPLACE INTO main.meta (key, value) VALUES ('last_pulled_normal_ts', '500'), ('last_push_ts', '500')`)
	// Unsynced local trash (synced_at=0) MUST be preserved.
	if _, err := db.ExecContext(ctx, `INSERT INTO main.nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, is_trashed, trashed_at, created_at, updated_at, synced_at) VALUES ('unsynced_t', 'vault_root', 'a.txt', 'file', 'text/plain', 'doc', 1, 1, 100, 100, 100, 0)`); err != nil {
		t.Fatalf("insert unsynced trash: %v", err)
	}
	// Previously synced trash older than local safeCutoff MUST be pruned.
	if _, err := db.ExecContext(ctx, `INSERT INTO main.nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, is_trashed, trashed_at, created_at, updated_at, synced_at) VALUES ('synced_t', 'vault_root', 'b.txt', 'file', 'text/plain', 'doc', 1, 1, 100, 100, 100, 200)`); err != nil {
		t.Fatalf("insert synced trash: %v", err)
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin tx: %v", err)
	}
	defer tx.Rollback()

	if err := pruneRemotelyDeletedNodes(ctx, tx, true); err != nil {
		t.Fatalf("pruneRemotelyDeletedNodes: %v", err)
	}
	var unsyncedCount, syncedCount int
	_ = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE id = 'unsynced_t'`).Scan(&unsyncedCount)
	_ = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE id = 'synced_t'`).Scan(&syncedCount)
	if unsyncedCount != 1 {
		t.Fatalf("expected unsynced dirty trash preserved, got count=%d", unsyncedCount)
	}
	if syncedCount != 0 {
		t.Fatalf("expected synced old dirty trash pruned, got count=%d", syncedCount)
	}
}

func TestR04_WriteTempSQLiteAndCountErrorsOnCorruptBytes(t *testing.T) {
	if _, _, err := writeTempSQLiteAndCount(context.Background(), []byte("not a sqlite database")); err == nil {
		t.Fatalf("expected error on corrupt SQLite bytes")
	}
}
