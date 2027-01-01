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
