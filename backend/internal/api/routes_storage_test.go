package api

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestCreateStorageChannelResetsOldChannelState(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	ndb, err := vfs.OpenNormalDB(ctx, filepath.Join(tmp, "normal.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = ndb.Close() }()

	if _, err := ndb.DB().ExecContext(ctx, `INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, dead_bytes, is_encrypted, created_at) VALUES ('b-old', 'individual', 111, 2, 10, 50, 1, 0, 0, 1000)`); err != nil {
		t.Fatalf("insert blob: %v", err)
	}
	if _, err := ndb.DB().ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at) VALUES ('n-old', 'root', 'old.txt', 'file', 'text/plain', 'doc', 50, 'b-old', 0, 1000, 1000)`); err != nil {
		t.Fatalf("insert node: %v", err)
	}
	if _, err := ndb.DB().ExecContext(ctx, `INSERT OR REPLACE INTO meta (key, value) VALUES ('dirty_normal', '1'), ('last_pulled_normal_msg_id', '42')`); err != nil {
		t.Fatalf("set meta: %v", err)
	}

	vh := crypto.NewVaultKeyHolder(0, nil)
	mk := make([]byte, crypto.VaultKeySize)
	mk[0] = 7
	if err := vh.Unlock(mk); err != nil {
		t.Fatalf("unlock vault: %v", err)
	}

	srv := &Server{normalDB: ndb, vaultDeps: vaultDeps{vaultDB: vfs.NewVaultDB(filepath.Join(tmp, "vault.vdb")), vaultHolder: vh}}
	srv.resetStateForNewChannel(ctx, true)

	var nodeCount int
	if err := ndb.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE id != 'root'`).Scan(&nodeCount); err != nil {
		t.Fatalf("count nodes: %v", err)
	}
	if nodeCount != 0 {
		t.Fatalf("expected normalDB nodes reset to 0, got %d", nodeCount)
	}
	var dirty string
	_ = ndb.DB().QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'dirty_normal'`).Scan(&dirty)
	if dirty == "1" {
		t.Fatalf("expected dirty_normal NOT to be set after channel switch reset")
	}
	if vh.IsUnlocked() {
		t.Fatalf("expected Vault to be locked after channel switch reset")
	}
}
