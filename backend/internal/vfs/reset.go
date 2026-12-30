package vfs

import (
	"context"
	"database/sql"
	"fmt"
)

// ResetNormalDriveData clears all cached files, folders, blobs, sync deltas, and transfer jobs
// for the Normal Drive while preserving the `meta` table (active channel/topic IDs).
// Does NOT touch Telegram login/credentials in secrets.enc.
func ResetNormalDriveData(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("vfs.resetNormalDriveData: begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	stmts := []string{
		`DELETE FROM node_props`,
		`DELETE FROM nodes`,
		`DELETE FROM blobs`,
		`DELETE FROM sync_deltas`,
		`DELETE FROM transfer_jobs`,
	}
	for _, s := range stmts {
		if _, err := tx.ExecContext(ctx, s); err != nil {
			return fmt.Errorf("vfs.resetNormalDriveData: exec %q: %w", s, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("vfs.resetNormalDriveData: commit: %w", err)
	}
	return SeedRootNode(ctx, db, NormalRootID, NormalRootName)
}
