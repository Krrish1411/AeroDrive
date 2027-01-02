package api

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func TestR06_RepackLocksCanonicalBlobContention(t *testing.T) {
	srv := &Server{}
	relVol, ok := srv.tryAcquireRepackLocks("normal", "blob-zip-1")
	if !ok {
		t.Fatalf("expected volume repack lock acquired")
	}
	if _, ok2 := srv.tryAcquireRepackLocks("normal", "folder-1", "blob-zip-1"); ok2 {
		t.Fatalf("expected folder repack contending on blob-zip-1 to be rejected")
	}
	// Failed multi-lock must not have leaked folder-1 lock.
	relFolder, ok3 := srv.tryAcquireRepackLocks("normal", "folder-1")
	if !ok3 {
		t.Fatalf("expected folder-1 lock free after failed multi-lock acquire")
	}
	relFolder()
	relVol()
}

func TestR06_DrainChannelDeletesBisectsMessageIDInvalid(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "local_state.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE pending_tg_deletes (id INTEGER PRIMARY KEY AUTOINCREMENT, channel_id INTEGER, message_id INTEGER, created_at INTEGER, attempts INTEGER DEFAULT 0, last_error TEXT DEFAULT '')`); err != nil {
		t.Fatalf("create table: %v", err)
	}
	for _, mid := range []int64{101, 102, 103, 104} {
		if _, err := db.Exec(`INSERT INTO pending_tg_deletes (channel_id, message_id, created_at) VALUES (55, ?, 1)`, mid); err != nil {
			t.Fatalf("insert %d: %v", mid, err)
		}
	}
	srv := &Server{
		tgDeps: tgDeps{
			deleteMsgs: func(_ context.Context, _ int64, ids []int) error {
				for _, id := range ids {
					if id == 103 {
						return errors.New("MESSAGE_ID_INVALID")
					}
				}
				return nil
			},
		},
	}
	drained := srv.drainChannelDeletesWithBisect(context.Background(), db, 55, []int{101, 102, 103, 104}, []int64{1, 2, 3, 4})
	if drained != 3 {
		t.Fatalf("expected 3 valid messages deleted via bisection, got %d", drained)
	}
	var rem int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pending_tg_deletes`).Scan(&rem); err != nil {
		t.Fatalf("count remaining: %v", err)
	}
	if rem != 0 {
		t.Fatalf("expected 0 rows remaining after bisection, got %d", rem)
	}
}
