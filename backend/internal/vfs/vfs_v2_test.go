package vfs

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestOpenNormalDBSetsV2SchemaInfo(t *testing.T) {
	ctx := context.Background()
	ndb, err := OpenNormalDB(ctx, filepath.Join(t.TempDir(), "normal_vfs.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer ndb.Close()

	userVer, minReader, err := ReadSchemaInfo(ctx, ndb.DB())
	if err != nil {
		t.Fatalf("ReadSchemaInfo: %v", err)
	}
	if userVer != 2 || minReader != 2 {
		t.Fatalf("expected (userVer=2, minReader=2), got (%d, %d)", userVer, minReader)
	}
}

func TestForwardCompatGuard(t *testing.T) {
	ctx := context.Background()

	t.Run("user_version too new", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "future_uv.db")
		ndb, err := OpenNormalDB(ctx, p)
		if err != nil {
			t.Fatalf("OpenNormalDB: %v", err)
		}
		if _, err := ndb.DB().ExecContext(ctx, `PRAGMA user_version = 99`); err != nil {
			t.Fatalf("set user_version: %v", err)
		}
		_ = ndb.Close()

		_, err = OpenNormalDB(ctx, p)
		if !errors.Is(err, ErrVFSVersionTooNew) {
			t.Fatalf("expected ErrVFSVersionTooNew, got %v", err)
		}
	})

	t.Run("min_reader_version too new", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "future_mr.db")
		ndb, err := OpenNormalDB(ctx, p)
		if err != nil {
			t.Fatalf("OpenNormalDB: %v", err)
		}
		if _, err := ndb.DB().ExecContext(ctx, `UPDATE meta SET value = '99' WHERE key = 'min_reader_version'`); err != nil {
			t.Fatalf("set min_reader_version: %v", err)
		}
		_ = ndb.Close()

		_, err = OpenNormalDB(ctx, p)
		if !errors.Is(err, ErrVFSVersionTooNew) {
			t.Fatalf("expected ErrVFSVersionTooNew, got %v", err)
		}
	})
}

func TestFutureNodeAndBlobTypesAllowed(t *testing.T) {
	ctx := context.Background()
	ndb, err := OpenNormalDB(ctx, filepath.Join(t.TempDir(), "ext.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer ndb.Close()

	now := time.Now().Unix()
	_, err = ndb.DB().ExecContext(ctx, `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, created_at)
VALUES ('b1', 'version_pack', 100, 1, 10, 42, ?)`, now)
	if err != nil {
		t.Fatalf("insert future blob kind: %v", err)
	}

	_, err = ndb.DB().ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, category, blob_id, ext_json, rev, updated_by_device, created_at, updated_at)
VALUES ('n1', 'root', 'Scratchpad', 'note', 'custom', 'b1', '{"pinned":true}', 3, 'dev-1', ?, ?)`, now, now)
	if err != nil {
		t.Fatalf("insert future node_type: %v", err)
	}
}

func TestNodePropsCRUDAndCascade(t *testing.T) {
	ctx := context.Background()
	ndb, err := OpenNormalDB(ctx, filepath.Join(t.TempDir(), "props.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer ndb.Close()

	now := time.Now().Unix()
	if _, err := ndb.DB().ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, created_at, updated_at)
VALUES ('node_1', 'root', 'Photo.jpg', 'file', ?, ?)`, now, now); err != nil {
		t.Fatalf("insert node: %v", err)
	}

	for _, tag := range []string{"goa", "family", "favorite"} {
		if err := SetNodeProp(ctx, ndb.DB(), "node_1", "tags", tag, `{"v":1}`); err != nil {
			t.Fatalf("SetNodeProp %s: %v", tag, err)
		}
	}

	props, err := GetNodeProps(ctx, ndb.DB(), "node_1", "tags")
	if err != nil {
		t.Fatalf("GetNodeProps: %v", err)
	}
	if len(props) != 3 {
		t.Fatalf("expected 3 props, got %d", len(props))
	}

	ids, err := ListNodeIDsByProp(ctx, ndb.DB(), "tags", "goa")
	if err != nil {
		t.Fatalf("ListNodeIDsByProp: %v", err)
	}
	if len(ids) != 1 || ids[0] != "node_1" {
		t.Fatalf("unexpected ListNodeIDsByProp result: %v", ids)
	}

	if err := DeleteNodeProp(ctx, ndb.DB(), "node_1", "tags", "family"); err != nil {
		t.Fatalf("DeleteNodeProp: %v", err)
	}
	props, err = GetNodeProps(ctx, ndb.DB(), "node_1", "")
	if err != nil {
		t.Fatalf("GetNodeProps after delete: %v", err)
	}
	if len(props) != 2 {
		t.Fatalf("expected 2 props after delete, got %d", len(props))
	}

	if _, err := ndb.DB().ExecContext(ctx, `DELETE FROM nodes WHERE id = 'node_1'`); err != nil {
		t.Fatalf("delete node: %v", err)
	}
	var count int
	if err := ndb.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM node_props WHERE node_id = 'node_1'`).Scan(&count); err != nil && !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("count node_props: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected 0 props after node cascade delete, got %d", count)
	}
}

func TestVaultDBUnlockAppliesV2Schema(t *testing.T) {
	ctx := context.Background()
	vdb := NewVaultDB(filepath.Join(t.TempDir(), "vault_vfs.vdb"))
	key := make([]byte, vaultKeySize)
	for i := range key {
		key[i] = byte(i + 1)
	}
	if err := vdb.Unlock(ctx, key); err != nil {
		t.Fatalf("Unlock: %v", err)
	}
	defer vdb.Lock()

	db, err := vdb.DB()
	if err != nil {
		t.Fatalf("vdb.DB: %v", err)
	}
	userVer, minReader, err := ReadSchemaInfo(ctx, db)
	if err != nil {
		t.Fatalf("ReadSchemaInfo: %v", err)
	}
	if userVer != 2 || minReader != 2 {
		t.Fatalf("expected VaultDB (userVer=2, minReader=2), got (%d, %d)", userVer, minReader)
	}
}
