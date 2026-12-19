package syncer

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestDeltaLogCaptionAndZstdEncoding(t *testing.T) {
	ctx := context.Background()
	ndb, err := vfs.OpenNormalDB(ctx, filepath.Join(t.TempDir(), "sync.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB failed: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	db := ndb.DB()

	if err := AppendDelta(ctx, db, "INSERT", "nodes", "n1", `{"name":"a.jpg"}`); err != nil {
		t.Fatalf("AppendDelta failed: %v", err)
	}
	pending, err := ListPendingDeltas(ctx, db)
	if err != nil || len(pending) != 1 || pending[0].RowID != "n1" {
		t.Fatalf("ListPendingDeltas mismatch: %+v err=%v", pending, err)
	}

	zst, err := EncodeDeltasZstd(ctx, pending)
	if err != nil || len(zst) == 0 {
		t.Fatalf("EncodeDeltasZstd failed: len=%d err=%v", len(zst), err)
	}
	if err := MarkDeltasUploaded(ctx, db, pending[0].Seq); err != nil {
		t.Fatalf("MarkDeltasUploaded failed: %v", err)
	}
	after, _ := ListPendingDeltas(ctx, db)
	if len(after) != 0 {
		t.Fatalf("expected 0 pending deltas after mark uploaded, got %d", len(after))
	}

	capStr := FormatSyncCaption("normal", "delta", 12, 11, "dev-linux")
	parsed, ok := ParseSyncCaption(capStr)
	if !ok || parsed.Drive != "normal" || parsed.Kind != "delta" || parsed.RevID != 12 || parsed.ParentRev != 11 || parsed.DeviceID != "dev-linux" {
		t.Fatalf("ParseSyncCaption mismatch: %q -> %+v ok=%t", capStr, parsed, ok)
	}
}

func TestReconcileAutoMergeAndConflictResolution(t *testing.T) {
	// Different node_ids -> auto-merge with 0 conflicts.
	local := []DeltaEntry{{RowID: "n1", Op: "UPDATE", PayloadJSON: `{"name":"A"}`, CreatedAt: 100}}
	remote := []DeltaEntry{{RowID: "n2", Op: "UPDATE", PayloadJSON: `{"name":"B"}`, CreatedAt: 101}}

	merged, conflicts := ReconcileDeltas("normal", local, remote)
	if len(merged) != 2 || len(conflicts) != 0 {
		t.Fatalf("expected 2 auto-merged and 0 conflicts, got merged=%d conflicts=%d", len(merged), len(conflicts))
	}

	// Same node_id modified differently -> Conflict emitted.
	remoteSame := []DeltaEntry{{RowID: "n1", Op: "UPDATE", PayloadJSON: `{"name":"A-cloud"}`, CreatedAt: 102}}
	_, conflicts = ReconcileDeltas("normal", local, remoteSame)
	if len(conflicts) != 1 || conflicts[0].RowID != "n1" {
		t.Fatalf("expected 1 conflict for n1, got %+v", conflicts)
	}

	var emitted string
	cs := NewCloudSync("dev-1", nil, func(ev string, _ any) { emitted = ev })
	defer cs.Stop()
	cs.AddConflicts(conflicts)
	if emitted != "sync.conflict" || len(cs.ListConflicts()) != 1 {
		t.Fatalf("expected sync.conflict emitted and 1 stored conflict")
	}

	res, err := cs.Resolve(conflicts[0].ID, ResolutionKeepBoth)
	if err != nil || res.Resolution != ResolutionKeepBoth || len(cs.ListConflicts()) != 0 {
		t.Fatalf("Resolve failed: %+v err=%v", res, err)
	}
}
