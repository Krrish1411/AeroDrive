package syncer

import (
	"fmt"
	"sync/atomic"
	"testing"
	"time"
)

func TestReconcileDeltasLogicalClockAndCompositeKey(t *testing.T) {
	// Device A clock is skewed +5 min ahead (CreatedAt=300) but older logical Rev=1.
	// Device B edited later (Rev=2, CreatedAt=120).
	local := []DeltaEntry{
		{Seq: 1, Op: "update", TableName: "nodes", RowID: "same-id", PayloadJSON: `{"v":"stale"}`, Rev: 1, DeviceID: "devA", CreatedAt: 300},
		{Seq: 2, Op: "update", TableName: "nodes", RowID: "same-id", PayloadJSON: `{"v":"newer"}`, Rev: 2, DeviceID: "devB", CreatedAt: 120},
		{Seq: 3, Op: "update", TableName: "node_props", RowID: "same-id", PayloadJSON: `{"p":"prop"}`, Rev: 1, DeviceID: "devA", CreatedAt: 100},
	}
	merged, conflicts := ReconcileDeltas("normal", local, nil)
	if len(conflicts) != 0 {
		t.Fatalf("expected 0 conflicts, got %d", len(conflicts))
	}
	if len(merged) != 2 {
		t.Fatalf("expected 2 distinct (table, row_id) entries, got %d (%+v)", len(merged), merged)
	}
	var gotNodes string
	for _, m := range merged {
		if m.TableName == "nodes" {
			gotNodes = m.PayloadJSON
		}
	}
	if gotNodes != `{"v":"newer"}` {
		t.Fatalf("expected newer logical Rev=2 to win over skewed wall clock, got %q", gotNodes)
	}
}

func TestCloudSyncConflictCapEnforced(t *testing.T) {
	var overflowFired atomic.Bool
	cs := NewCloudSync("dev1", nil, func(ev string, _ any) {
		if ev == "sync.conflict_overflow" {
			overflowFired.Store(true)
		}
	})
	list := make([]Conflict, 230)
	for i := range list {
		list[i] = Conflict{ID: fmt.Sprintf("c-%d", i), Drive: "normal", RowID: fmt.Sprintf("r-%d", i)}
	}
	cs.AddConflicts(list)
	if got := len(cs.ListConflicts()); got != maxStoredConflicts {
		t.Fatalf("expected conflicts capped at %d, got %d", maxStoredConflicts, got)
	}
	if !overflowFired.Load() {
		t.Fatalf("expected sync.conflict_overflow event to fire")
	}
}

func TestCloudSyncManualFlushPendingDuringAutoFlush(t *testing.T) {
	autoStarted := make(chan struct{})
	releaseAuto := make(chan struct{})
	manualCalled := make(chan struct{}, 1)

	cs := NewCloudSync("dev1", func(_ string) error {
		close(autoStarted)
		<-releaseAuto
		return nil
	}, nil)
	cs.SetManualFlushHandler(func(_ string) error {
		manualCalled <- struct{}{}
		return nil
	})
	cs.SetDebounce(10*time.Millisecond, 50*time.Millisecond)
	cs.MarkDirty("normal")
	<-autoStarted
	cs.FlushManual("normal")
	close(releaseAuto)

	select {
	case <-manualCalled:
	case <-time.After(2 * time.Second):
		t.Fatalf("expected onManualFlush to run immediately after in-flight auto flush")
	}
}
