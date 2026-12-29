package tg

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/krrish1411/aerodrive/backend/internal/thumbs"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

// TestVaultThumbnailNeverUploaded verifies Finding #1:
// SyncThumbnail MUST immediately no-op for drive=="vault" without touching Telegram.
func TestVaultThumbnailNeverUploaded(t *testing.T) {
	ctx := context.Background()
	ndb, err := vfs.OpenNormalDB(ctx, filepath.Join(t.TempDir(), "normal.db"))
	if err != nil {
		t.Fatalf("open normal db: %v", err)
	}
	defer func() { _ = ndb.Close() }()

	packMgr := thumbs.NewActivePackManager(t.TempDir())
	// Pass a non-nil GotdBlobStore with zero credentials; if SyncThumbnail attempted
	// any upload or pack append for vault, it would mutate packMgr or panic/log.
	ts := NewThumbSyncer(&GotdBlobStore{}, ndb, nil, packMgr, nil)
	ts.SyncThumbnail(ctx, "vault", "vault-node-1", []byte("fake-jpeg-bytes"))

	if got := packMgr.CurrentBlobID("vault"); got != "" {
		t.Fatalf("Finding #1 regression: vault thumbnail pack was touched: %s", got)
	}
}

// TestRestoreNormalSnapshotMergesDirtyLocalEdits verifies Finding #3:
// pulling an older remote snapshot while dirty_normal='1' must NOT overwrite
// newer local renames or wipe locally created unsent files.
func TestRestoreNormalSnapshotMergesDirtyLocalEdits(t *testing.T) {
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

	// Remote has node-1 named "old.txt" (updated_at=100) and node-remote (updated_at=150).
	_, err = remoteDB.DB().ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, is_trashed, created_at, updated_at)
VALUES
  ('node-1', 'root', 'old.txt', 'file', 'text/plain', 'doc', 10, 0, 100, 100),
  ('node-remote', 'root', 'from-phone.txt', 'file', 'text/plain', 'doc', 20, 0, 150, 150)`)
	if err != nil {
		t.Fatalf("seed remote: %v", err)
	}
	_ = remoteDB.Close()

	// Local has newer rename of node-1 ("renamed.txt", updated_at=200) and brand-new unsent node-local.
	_, err = localDB.DB().ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, is_trashed, created_at, updated_at)
VALUES
  ('node-1', 'root', 'renamed.txt', 'file', 'text/plain', 'doc', 10, 0, 100, 200),
  ('node-local', 'root', 'unsent.txt', 'file', 'text/plain', 'doc', 30, 0, 210, 210)`)
	if err != nil {
		t.Fatalf("seed local: %v", err)
	}
	_, _ = localDB.DB().ExecContext(ctx, `INSERT OR REPLACE INTO meta (key, value) VALUES ('dirty_normal', '1')`)

	if _, err := restoreNormalSnapshot(ctx, localDB.DB(), remotePath); err != nil {
		t.Fatalf("restoreNormalSnapshot: %v", err)
	}

	var name1 string
	if err := localDB.DB().QueryRowContext(ctx, `SELECT name FROM nodes WHERE id = 'node-1'`).Scan(&name1); err != nil {
		t.Fatalf("query node-1: %v", err)
	}
	if name1 != "renamed.txt" {
		t.Fatalf("Finding #3 regression: newer local rename overwritten with %q", name1)
	}

	var localCount, remoteCount int
	_ = localDB.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE id = 'node-local'`).Scan(&localCount)
	_ = localDB.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE id = 'node-remote'`).Scan(&remoteCount)
	if localCount != 1 || remoteCount != 1 {
		t.Fatalf("expected both node-local (got %d) and node-remote (got %d) after merge", localCount, remoteCount)
	}
}

// TestRestoreNormalSnapshotPrunesPermanentlyDeletedTrash verifies Task 1.3 (P-10):
// when src.nodes omits a previously trashed node ID and dirty_normal == 0,
// restoreNormalSnapshot removes that row from main.nodes.
func TestRestoreNormalSnapshotPrunesPermanentlyDeletedTrash(t *testing.T) {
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
VALUES ('keep-1', 'root', 'keep.txt', 'file', 'text/plain', 'doc', 10, 0, 100, 200)`)
	if err != nil {
		t.Fatalf("seed remote: %v", err)
	}
	_ = remoteDB.Close()

	_, err = localDB.DB().ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, is_trashed, trashed_at, created_at, updated_at)
VALUES
  ('keep-1', 'root', 'keep.txt', 'file', 'text/plain', 'doc', 10, 0, NULL, 100, 100),
  ('deleted-1', 'root', 'gone.txt', 'file', 'text/plain', 'doc', 10, 1, 120, 100, 120)`)
	if err != nil {
		t.Fatalf("seed local: %v", err)
	}

	if _, err := restoreNormalSnapshot(ctx, localDB.DB(), remotePath); err != nil {
		t.Fatalf("restoreNormalSnapshot: %v", err)
	}

	var deletedCount, keepCount int
	_ = localDB.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE id = 'deleted-1'`).Scan(&deletedCount)
	_ = localDB.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE id = 'keep-1'`).Scan(&keepCount)
	if deletedCount != 0 || keepCount != 1 {
		t.Fatalf("expected deleted-1 pruned (got %d) and keep-1 retained (got %d)", deletedCount, keepCount)
	}
}
