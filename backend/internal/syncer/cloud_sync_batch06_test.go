package syncer

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestCloudSyncSerializesFlushesAndSkipsSuddenDropRetry(t *testing.T) {
	var inFlight, maxInFlight, calls atomic.Int32
	cs := NewCloudSync("dev-1", func(_ string) error {
		calls.Add(1)
		cur := inFlight.Add(1)
		for {
			prev := maxInFlight.Load()
			if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
				break
			}
		}
		time.Sleep(40 * time.Millisecond)
		inFlight.Add(-1)
		return vfs.ErrVFSSuddenDrop
	}, nil)

	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = cs.FlushNow("normal")
		}()
	}
	wg.Wait()
	cs.Stop()
	if maxInFlight.Load() > 1 {
		t.Fatalf("expected serialized per-drive flush (maxInFlight=1), got %d", maxInFlight.Load())
	}
	if calls.Load() == 0 {
		t.Fatalf("expected at least one flush call")
	}
}

func TestReconcileDeltasStableSeqTieBreak(t *testing.T) {
	local := []DeltaEntry{
		{Seq: 2, RowID: "a", Op: "update", PayloadJSON: "v2", CreatedAt: 100},
		{Seq: 1, RowID: "a", Op: "update", PayloadJSON: "v1", CreatedAt: 100},
	}
	merged, conflicts := ReconcileDeltas("normal", local, nil)
	if len(conflicts) != 0 || len(merged) != 1 {
		t.Fatalf("unexpected reconcile result: merged=%+v conflicts=%+v", merged, conflicts)
	}
	if merged[0].PayloadJSON != "v2" {
		t.Fatalf("expected higher Seq (2 -> v2) to win same-second tie-break, got %+v", merged[0])
	}
}

func TestCloudSyncPersistsConflictsAcrossRestart(t *testing.T) {
	ldb, err := vfs.OpenLocalDB(t.Context(), filepath.Join(t.TempDir(), "local.db"))
	if err != nil {
		t.Fatalf("OpenLocalDB: %v", err)
	}
	defer func() { _ = ldb.Close() }()

	cs1 := NewCloudSync("dev-1", nil, nil)
	cs1.SetConflictDB(ldb.DB())
	cs1.AddConflicts([]Conflict{{ID: "cf-1", Drive: "normal", RowID: "n1", Local: DeltaEntry{CreatedAt: 10}, Remote: DeltaEntry{CreatedAt: 10}}})

	cs2 := NewCloudSync("dev-1", nil, nil)
	cs2.SetConflictDB(ldb.DB())
	list := cs2.ListConflicts()
	if len(list) != 1 || list[0].ID != "cf-1" {
		t.Fatalf("expected conflict cf-1 restored from local_state.db, got %+v", list)
	}
	if _, err := cs2.Resolve("cf-1", ResolutionKeepLocal); err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	cs3 := NewCloudSync("dev-1", nil, nil)
	cs3.SetConflictDB(ldb.DB())
	if len(cs3.ListConflicts()) != 0 {
		t.Fatalf("expected resolved conflict deleted from local_state.db")
	}
}

func TestFlushNowContextWaitsForActiveAndRedirtyFlush(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	wantErr := errors.New("redirty-boom")

	cs := NewCloudSync("dev-1", func(_ string) error {
		n := calls.Add(1)
		if n == 1 {
			close(started)
			<-release
			return nil
		}
		return wantErr
	}, nil)

	firstDone := make(chan error, 1)
	go func() {
		firstDone <- cs.FlushNowContext(t.Context(), "normal")
	}()
	<-started

	secondDone := make(chan error, 1)
	go func() {
		secondDone <- cs.FlushNowContext(t.Context(), "normal")
	}()
	time.Sleep(25 * time.Millisecond)
	select {
	case err := <-secondDone:
		t.Fatalf("M-H12: FlushNowContext returned early while active flush still running: %v", err)
	default:
	}

	close(release)
	if err := <-firstDone; !errors.Is(err, wantErr) {
		t.Fatalf("M-H12: expected first waiter to observe redirty err %v, got %v", wantErr, err)
	}
	err2 := <-secondDone
	if calls.Load() < 2 {
		t.Fatalf("M-H12: expected redirty flush to execute, calls=%d err2=%v", calls.Load(), err2)
	}
	cs.Stop()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := cs.FlushNowContext(ctx, "normal"); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}
