package engine

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func finalizeOldRepackBlobTx(
	ctx context.Context,
	tx *sql.Tx,
	oldBlobID string,
	oldRef vfs.TelegramBlobRef,
	purgeTrashed bool,
) ([]vfs.TelegramBlobRef, error) {
	if purgeTrashed {
		if _, err := tx.ExecContext(ctx, `DELETE FROM nodes WHERE blob_id = ? AND node_type = 'zip_entry' AND is_trashed = 1`, oldBlobID); err != nil {
			return nil, fmt.Errorf("engine.repackFolder: purge trashed entries: %w", err)
		}
	} else {
		var trashedMid int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM nodes WHERE blob_id = ? AND is_trashed = 1`, oldBlobID).Scan(&trashedMid); err != nil {
			return nil, fmt.Errorf("engine.repackFolder: recheck trashed: %w", err)
		}
		if trashedMid > 0 {
			return nil, ErrRepackHasTrashedEntries
		}
	}
	var left int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM nodes WHERE blob_id = ?`, oldBlobID).Scan(&left); err != nil {
		return nil, fmt.Errorf("engine.repackFolder: count old blob refs: %w", err)
	}
	if left != 0 {
		return nil, nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE nodes SET thumb_blob_id = NULL WHERE thumb_blob_id = ?`, oldBlobID); err != nil {
		return nil, fmt.Errorf("engine.repackFolder: clear thumb refs: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM blobs WHERE id = ?`, oldBlobID); err != nil {
		return nil, fmt.Errorf("engine.repackFolder: delete old blob: %w", err)
	}
	if oldRef.MessageID > 0 {
		return []vfs.TelegramBlobRef{oldRef}, nil
	}
	return nil, nil
}
