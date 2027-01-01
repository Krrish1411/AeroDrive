package vfs

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// CheckpointWALTruncate runs PRAGMA wal_checkpoint(TRUNCATE), retrying briefly if busy != 0.
func CheckpointWALTruncate(ctx context.Context, db *sql.DB) error {
	if db == nil {
		return nil
	}
	var busy, logFrames, checkpointed int
	for attempt := 0; attempt < 5; attempt++ {
		if err := db.QueryRowContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`).Scan(&busy, &logFrames, &checkpointed); err != nil {
			return fmt.Errorf("vfs.walCheckpoint: %w", err)
		}
		if busy == 0 && (logFrames == 0 || checkpointed >= logFrames) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(60 * time.Millisecond):
		}
	}
	return fmt.Errorf("vfs.walCheckpoint: incomplete (busy=%d log=%d checkpointed=%d)", busy, logFrames, checkpointed)
}
