package vfs

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
)

func listUserTables(t *testing.T, ctx context.Context, db *sql.DB) map[string]bool {
	t.Helper()
	rows, err := db.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		t.Fatalf("list tables: %v", err)
	}
	defer rows.Close()

	out := make(map[string]bool)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan table name: %v", err)
		}
		out[name] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows err: %v", err)
	}
	return out
}

func TestCloudAndLocalDBTableSplit(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	ndb, err := OpenNormalDB(ctx, filepath.Join(dir, "normal_vfs.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer ndb.Close()

	ldb, err := OpenLocalDB(ctx, filepath.Join(dir, "local_state.db"))
	if err != nil {
		t.Fatalf("OpenLocalDB: %v", err)
	}
	defer ldb.Close()

	cloudTables := listUserTables(t, ctx, ndb.DB())
	for _, want := range []string{"meta", "blobs", "nodes", "node_props", "sync_deltas"} {
		if !cloudTables[want] {
			t.Fatalf("normal_vfs.db missing expected cloud table %q (got %v)", want, cloudTables)
		}
	}
	for _, forbid := range []string{"transfer_jobs", "sync_folders", "pending_tg_deletes"} {
		if cloudTables[forbid] {
			t.Fatalf("normal_vfs.db must NOT contain local table %q", forbid)
		}
	}

	localTables := listUserTables(t, ctx, ldb.DB())
	wantLocal := map[string]bool{
		"transfer_jobs":      true,
		"sync_folders":       true,
		"pending_tg_deletes": true,
		"sync_folder_files":  true,
		"sync_folder_modes":  true,
	}
	if len(localTables) != len(wantLocal) {
		t.Fatalf("local_state.db expected %d tables, got %v", len(wantLocal), localTables)
	}
	for name := range wantLocal {
		if !localTables[name] {
			t.Fatalf("local_state.db missing expected table %q (got %v)", name, localTables)
		}
	}

	if err := ResetNormalDriveData(ctx, ndb.DB()); err != nil {
		t.Fatalf("ResetNormalDriveData failed on VFS v2: %v", err)
	}
	if err := ResetLocalStateData(ctx, ldb.DB()); err != nil {
		t.Fatalf("ResetLocalStateData failed: %v", err)
	}
}
