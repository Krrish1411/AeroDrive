package tg

import (
	"context"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestPruneRemotelyDeletedNodesPreservesUnsentLocalWithLegacyMillis(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	localDB, err := vfs.OpenNormalDB(ctx, filepath.Join(tmp, "local.db"))
	if err != nil {
		t.Fatalf("open local: %v", err)
	}
	defer func() { _ = localDB.Close() }()

	remoteDB, err := vfs.OpenNormalDB(ctx, filepath.Join(tmp, "remote.db"))
	if err != nil {
		t.Fatalf("open remote: %v", err)
	}
	defer func() { _ = remoteDB.Close() }()

	now := time.Now().Unix()
	cases := []struct {
		name         string
		lastPulledTs int64
	}{
		{name: "seconds", lastPulledTs: now - 10},
		{name: "legacy_millis", lastPulledTs: (now - 10) * 1000},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := localDB.DB().ExecContext(ctx, `DELETE FROM nodes WHERE id != 'root'`); err != nil {
				t.Fatalf("clear nodes: %v", err)
			}
			if _, err := localDB.DB().ExecContext(ctx, `
				INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, is_trashed, created_at, updated_at)
				VALUES ('local-unsent', 'root', 'new.txt', 'file', 'text/plain', 'doc', 12, 0, ?, ?)`, now, now); err != nil {
				t.Fatalf("insert local node: %v", err)
			}
			if _, err := localDB.DB().ExecContext(ctx, `INSERT OR REPLACE INTO meta (key, value) VALUES ('last_pulled_normal_ts', ?)`, strconv.FormatInt(tc.lastPulledTs, 10)); err != nil {
				t.Fatalf("set meta: %v", err)
			}
			if _, err := localDB.DB().ExecContext(ctx, `ATTACH DATABASE ? AS src`, filepath.Join(tmp, "remote.db")); err != nil {
				t.Fatalf("attach: %v", err)
			}
			defer func() { _, _ = localDB.DB().ExecContext(ctx, `DETACH DATABASE src`) }()

			tx, err := localDB.DB().BeginTx(ctx, nil)
			if err != nil {
				t.Fatalf("begin tx: %v", err)
			}
			if err := pruneRemotelyDeletedNodes(ctx, tx, true); err != nil {
				_ = tx.Rollback()
				t.Fatalf("prune failed: %v", err)
			}
			if err := tx.Commit(); err != nil {
				t.Fatalf("commit: %v", err)
			}

			var count int
			if err := localDB.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE id = 'local-unsent'`).Scan(&count); err != nil {
				t.Fatalf("count: %v", err)
			}
			if count != 1 {
				t.Fatalf("expected unsent local node to survive dirty merge (%s), got count=%d", tc.name, count)
			}
		})
	}
}

func TestPruneRemotelyDeletedNodesPreservesUnsentLocalLiveFiles(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	localDB, err := vfs.OpenNormalDB(ctx, filepath.Join(tmp, "local.db"))
	if err != nil {
		t.Fatalf("open local: %v", err)
	}
	defer func() { _ = localDB.Close() }()
	remotePath := filepath.Join(tmp, "remote.db")
	remoteDB, err := vfs.OpenNormalDB(ctx, remotePath)
	if err != nil {
		t.Fatalf("open remote: %v", err)
	}
	defer func() { _ = remoteDB.Close() }()

	now := time.Now().Unix()
	if _, err := localDB.DB().ExecContext(ctx, `
		INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, is_trashed, created_at, updated_at, synced_at)
		VALUES ('unsent-skew', 'root', 'skew.txt', 'file', 'text/plain', 'doc', 42, 0, ?, ?, 0)`, now-120, now-120); err != nil {
		t.Fatalf("insert unsent local node: %v", err)
	}
	if _, err := localDB.DB().ExecContext(ctx, `INSERT OR REPLACE INTO meta (key, value) VALUES ('last_pulled_normal_ts', ?), ('last_push_ts', ?)`,
		strconv.FormatInt(now-10, 10), strconv.FormatInt(now-10, 10)); err != nil {
		t.Fatalf("set meta: %v", err)
	}
	if _, err := localDB.DB().ExecContext(ctx, `ATTACH DATABASE ? AS src`, remotePath); err != nil {
		t.Fatalf("attach: %v", err)
	}
	defer func() { _, _ = localDB.DB().ExecContext(ctx, `DETACH DATABASE src`) }()

	tx, err := localDB.DB().BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin tx: %v", err)
	}
	if err := pruneRemotelyDeletedNodes(ctx, tx, true); err != nil {
		_ = tx.Rollback()
		t.Fatalf("prune failed: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}

	var count int
	if err := localDB.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE id = 'unsent-skew'`).Scan(&count); err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 1 {
		t.Fatalf("expected unsent local live node with created_at < lastPulledTs to survive, got count=%d", count)
	}
}

func TestMergeTableNodesDeterministicTieBreakAndConflict(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	dbAPath := filepath.Join(tmp, "a.db")
	dbBPath := filepath.Join(tmp, "b.db")
	dbA, err := vfs.OpenNormalDB(ctx, dbAPath)
	if err != nil {
		t.Fatalf("open dbA: %v", err)
	}
	defer func() { _ = dbA.Close() }()
	dbB, err := vfs.OpenNormalDB(ctx, dbBPath)
	if err != nil {
		t.Fatalf("open dbB: %v", err)
	}
	defer func() { _ = dbB.Close() }()

	const ts = int64(1700000500)
	if _, err := dbA.DB().ExecContext(ctx, `INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, dead_bytes, is_encrypted, created_at) VALUES ('b-1', 'individual', 1, 2, 10, 10, 1, 0, 0, ?)`, ts); err != nil {
		t.Fatalf("insert blob A: %v", err)
	}
	if _, err := dbA.DB().ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at) VALUES ('x', 'root', 'alpha.txt', 'file', 'text/plain', 'doc', 10, 'b-1', 0, ?, ?)`, ts, ts); err != nil {
		t.Fatalf("insert A: %v", err)
	}
	if _, err := dbB.DB().ExecContext(ctx, `INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, dead_bytes, is_encrypted, created_at) VALUES ('b-2', 'individual', 1, 2, 11, 10, 1, 0, 0, ?)`, ts); err != nil {
		t.Fatalf("insert blob B: %v", err)
	}
	if _, err := dbB.DB().ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at) VALUES ('x', 'root', 'zeta.txt', 'file', 'text/plain', 'doc', 10, 'b-2', 0, ?, ?)`, ts, ts); err != nil {
		t.Fatalf("insert B: %v", err)
	}

	_, conflictsA, err := restoreNormalSnapshotWithConflicts(ctx, dbA.DB(), dbBPath)
	if err != nil {
		t.Fatalf("merge B->A: %v", err)
	}
	if len(conflictsA) != 1 || conflictsA[0].RowID != "x" {
		t.Fatalf("expected 1 conflict for node x on A, got %+v", conflictsA)
	}
	// Reset dbB and merge dbA (now winner) into dbB; both must converge to the exact same row ('zeta.txt', 'b-2').
	dbCPath := filepath.Join(tmp, "c.db")
	dbC, err := vfs.OpenNormalDB(ctx, dbCPath)
	if err != nil {
		t.Fatalf("open dbC: %v", err)
	}
	defer func() { _ = dbC.Close() }()
	if _, err := dbC.DB().ExecContext(ctx, `INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, dead_bytes, is_encrypted, created_at) VALUES ('b-1', 'individual', 1, 2, 10, 10, 1, 0, 0, ?)`, ts); err != nil {
		t.Fatalf("insert blob C: %v", err)
	}
	if _, err := dbC.DB().ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at) VALUES ('x', 'root', 'alpha.txt', 'file', 'text/plain', 'doc', 10, 'b-1', 0, ?, ?)`, ts, ts); err != nil {
		t.Fatalf("insert C: %v", err)
	}
	if _, _, err := restoreNormalSnapshotWithConflicts(ctx, dbB.DB(), dbCPath); err != nil {
		t.Fatalf("merge C->B: %v", err)
	}

	var nameA, blobA, nameB, blobB string
	if err := dbA.DB().QueryRowContext(ctx, `SELECT name, blob_id FROM nodes WHERE id = 'x'`).Scan(&nameA, &blobA); err != nil {
		t.Fatalf("query A: %v", err)
	}
	if err := dbB.DB().QueryRowContext(ctx, `SELECT name, blob_id FROM nodes WHERE id = 'x'`).Scan(&nameB, &blobB); err != nil {
		t.Fatalf("query B: %v", err)
	}
	if nameA != nameB || blobA != blobB || nameA != "zeta.txt" || blobA != "b-2" {
		t.Fatalf("devices did not converge: A=(%s,%s) B=(%s,%s)", nameA, blobA, nameB, blobB)
	}
}
