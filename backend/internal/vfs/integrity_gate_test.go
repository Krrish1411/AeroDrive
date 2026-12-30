package vfs

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func seedTestNodes(t *testing.T, ctx context.Context, ndb *NormalDB, count int) {
	t.Helper()
	now := time.Now().Unix()
	for i := 0; i < count; i++ {
		id := fmt.Sprintf("n-%d", i)
		if _, err := ndb.DB().ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, created_at, updated_at)
VALUES (?, 'root', ?, 'file', ?, ?)`, id, id+".txt", now, now); err != nil {
			t.Fatalf("seed node %s: %v", id, err)
		}
	}
}

func TestIntegrityGateSuddenDropAndAllowWindow(t *testing.T) {
	ctx := context.Background()
	ndb, err := OpenNormalDB(ctx, filepath.Join(t.TempDir(), "gate.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer ndb.Close()

	seedTestNodes(t, ctx, ndb, 15)

	rep, err := CheckPreUploadIntegrity(ctx, ndb.DB())
	if err != nil {
		t.Fatalf("expected healthy DB to pass: %v", err)
	}
	if !rep.QuickCheckOK || rep.CurrentNodes != 15 {
		t.Fatalf("unexpected report: %+v", rep)
	}
	if err := RecordLastSyncedNodeCount(ctx, ndb.DB(), rep.CurrentNodes); err != nil {
		t.Fatalf("RecordLastSyncedNodeCount: %v", err)
	}

	// Simulate unexpected deletion of 10 of 15 nodes (67% drop) without AllowExplicitBulkDrop.
	if _, err := ndb.DB().ExecContext(ctx, `DELETE FROM nodes WHERE id != 'root' AND id < 'n-4'`); err != nil {
		t.Fatalf("delete nodes: %v", err)
	}
	// Ensure exact count is 5.
	if _, err := ndb.DB().ExecContext(ctx, `DELETE FROM nodes WHERE id IN ('n-5','n-6','n-7','n-8','n-9')`); err != nil {
		t.Fatalf("delete extra nodes: %v", err)
	}

	rep, err = CheckPreUploadIntegrity(ctx, ndb.DB())
	if !errors.Is(err, ErrVFSSuddenDrop) {
		t.Fatalf("expected ErrVFSSuddenDrop, got err=%v rep=%+v", err, rep)
	}
	if rep.BlockedReason != "unexpected_node_drop" {
		t.Fatalf("unexpected BlockedReason: %q", rep.BlockedReason)
	}

	// Now grant explicit bulk-drop window and re-check -> must pass.
	if err := AllowExplicitBulkDrop(ctx, ndb.DB(), time.Minute); err != nil {
		t.Fatalf("AllowExplicitBulkDrop: %v", err)
	}
	rep, err = CheckPreUploadIntegrity(ctx, ndb.DB())
	if err != nil {
		t.Fatalf("expected drop to pass during AllowExplicitBulkDrop window: %v", err)
	}
	if !rep.QuickCheckOK {
		t.Fatalf("expected QuickCheckOK=true, got %+v", rep)
	}
}

func TestIntegrityGateSmallDriveExempt(t *testing.T) {
	ctx := context.Background()
	ndb, err := OpenNormalDB(ctx, filepath.Join(t.TempDir(), "small.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer ndb.Close()

	seedTestNodes(t, ctx, ndb, 5)
	if err := RecordLastSyncedNodeCount(ctx, ndb.DB(), 5); err != nil {
		t.Fatalf("RecordLastSyncedNodeCount: %v", err)
	}

	if _, err := ndb.DB().ExecContext(ctx, `DELETE FROM nodes WHERE id IN ('n-1','n-2','n-3','n-4')`); err != nil {
		t.Fatalf("delete nodes: %v", err)
	}
	rep, err := CheckPreUploadIntegrity(ctx, ndb.DB())
	if err != nil {
		t.Fatalf("small drive (< 10 nodes) must not be blocked: %v (rep=%+v)", err, rep)
	}
	if rep.CurrentNodes != 1 {
		t.Fatalf("expected 1 node, got %d", rep.CurrentNodes)
	}
}
