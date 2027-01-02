package vfs

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"time"
)

// ResetNormalDriveData clears all cached files, folders, blobs, sync deltas, and transfer jobs
// for the Normal Drive while preserving the `meta` table (active channel/topic IDs).
// Does NOT touch Telegram login/credentials in secrets.enc.
func ResetNormalDriveData(ctx context.Context, db *sql.DB) error {
	err := WithImmediateWriteTx(ctx, db, func(tx *sql.Tx) error {
		stmts := []string{
			`DELETE FROM node_props`,
			`DELETE FROM nodes`,
			`DELETE FROM blobs`,
			`DELETE FROM sync_deltas`,
		}
		for _, s := range stmts {
			if _, err := tx.ExecContext(ctx, s); err != nil {
				return fmt.Errorf("vfs.resetNormalDriveData: exec %q: %w", s, err)
			}
		}
		until := strconv.FormatInt(time.Now().Add(2*time.Minute).Unix(), 10)
		if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO meta (key, value) VALUES (?, ?)`, MetaAllowBulkDropUntil, until); err != nil {
			return fmt.Errorf("vfs.resetNormalDriveData: allow bulk drop: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO meta (key, value) VALUES (?, '0')`, MetaLastSyncedNodeCount); err != nil {
			return fmt.Errorf("vfs.resetNormalDriveData: record node count: %w", err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	return SeedRootNode(ctx, db, NormalRootID, NormalRootName)
}
