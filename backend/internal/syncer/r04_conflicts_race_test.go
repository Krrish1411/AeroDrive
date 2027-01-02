package syncer

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	_ "modernc.org/sqlite"
)

func TestR04_AddConflictsAndResolveSerialized(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "local_state.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	cs := NewCloudSync("host", nil, nil)
	cs.SetConflictDB(db)

	var wg sync.WaitGroup
	const total = 40
	for i := 0; i < total; i++ {
		id := fmt.Sprintf("cf-%d", i)
		cf := Conflict{
			ID:     id,
			Drive:  "normal",
			RowID:  id,
			Local:  DeltaEntry{Op: "update", RowID: id, PayloadJSON: `{"name":"a"}`},
			Remote: DeltaEntry{Op: "update", RowID: id, PayloadJSON: `{"name":"b"}`},
		}
		wg.Add(2)
		go func() {
			defer wg.Done()
			cs.AddConflicts([]Conflict{cf})
		}()
		go func() {
			defer wg.Done()
			_, _ = cs.Resolve(id, "keep_local")
		}()
	}
	wg.Wait()

	// Resolve anything still in memory.
	for _, cf := range cs.ListConflicts() {
		if _, err := cs.Resolve(cf.ID, "keep_local"); err != nil {
			t.Fatalf("resolve remaining %s: %v", cf.ID, err)
		}
	}

	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sync_conflicts`).Scan(&count); err != nil {
		t.Fatalf("count sync_conflicts: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected 0 resurrected conflicts in SQLite, got %d", count)
	}
}
