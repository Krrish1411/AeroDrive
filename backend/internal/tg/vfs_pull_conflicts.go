package tg

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/syncer"
)

// detectNodeMergeConflicts finds rows modified differently on both local and remote
// when localDirty is true, or when both rows carry the same non-zero updated_at timestamp.
func detectNodeMergeConflicts(ctx context.Context, tx *sql.Tx, localDirty bool) ([]syncer.Conflict, error) {
	rows, err := tx.QueryContext(ctx, `
SELECT m.id,
       COALESCE(m.name, ''), COALESCE(m.parent_id, ''), COALESCE(m.blob_id, ''), COALESCE(m.is_trashed, 0), COALESCE(m.updated_at, 0),
       COALESCE(s.name, ''), COALESCE(s.parent_id, ''), COALESCE(s.blob_id, ''), COALESCE(s.is_trashed, 0), COALESCE(s.updated_at, 0)
FROM main.nodes m
JOIN src.nodes s ON s.id = m.id
WHERE m.id NOT IN ('root', 'vault_root')
  AND (COALESCE(m.name, '') != COALESCE(s.name, '')
    OR COALESCE(m.parent_id, '') != COALESCE(s.parent_id, '')
    OR COALESCE(m.blob_id, '') != COALESCE(s.blob_id, '')
    OR COALESCE(m.is_trashed, 0) != COALESCE(s.is_trashed, 0))
  AND (? = 1 OR COALESCE(m.updated_at, 0) = COALESCE(s.updated_at, 0))`, boolToInt(localDirty))
	if err != nil {
		return nil, fmt.Errorf("tg.detectNodeMergeConflicts: %w", err)
	}
	defer func() { _ = rows.Close() }()

	now := time.Now().Unix()
	var conflicts []syncer.Conflict
	for rows.Next() {
		var id, mName, mParent, mBlob, sName, sParent, sBlob string
		var mTrash, sTrash int
		var mUpd, sUpd int64
		if scanErr := rows.Scan(&id, &mName, &mParent, &mBlob, &mTrash, &mUpd, &sName, &sParent, &sBlob, &sTrash, &sUpd); scanErr != nil {
			return nil, fmt.Errorf("tg.detectNodeMergeConflicts scan: %w", scanErr)
		}
		localJSON, err := json.Marshal(map[string]any{"name": mName, "parent_id": mParent, "blob_id": mBlob, "is_trashed": mTrash})
		if err != nil {
			return nil, fmt.Errorf("tg.detectNodeMergeConflicts marshal local: %w", err)
		}
		remoteJSON, err := json.Marshal(map[string]any{"name": sName, "parent_id": sParent, "blob_id": sBlob, "is_trashed": sTrash})
		if err != nil {
			return nil, fmt.Errorf("tg.detectNodeMergeConflicts marshal remote: %w", err)
		}
		conflicts = append(conflicts, syncer.Conflict{
			ID:    fmt.Sprintf("node-%s-%d-%d", id, mUpd, sUpd),
			Drive: "normal",
			RowID: id,
			Local: syncer.DeltaEntry{
				Op:          "update",
				RowID:       id,
				PayloadJSON: string(localJSON),
				CreatedAt:   nonZeroTS(mUpd, now),
			},
			Remote: syncer.DeltaEntry{
				Op:          "update",
				RowID:       id,
				PayloadJSON: string(remoteJSON),
				CreatedAt:   nonZeroTS(sUpd, now),
			},
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("tg.detectNodeMergeConflicts rows: %w", err)
	}
	return conflicts, nil
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func nonZeroTS(v, fallback int64) int64 {
	if v > 0 {
		return v
	}
	return fallback
}

func shouldSkipNormalPull(force, restoreOverride bool) bool {
	return !force && restoreOverride
}

func shouldPullVaultSnapshot(vaultUnlocked, dirtyVault, restoreOverride bool, candCount int, vaultDBPath string) bool {
	return !vaultUnlocked && !dirtyVault && !restoreOverride && candCount > 0 && vaultDBPath != ""
}

func markPulledNodesSynced(ctx context.Context, tx *sql.Tx, ts int64) error {
	if _, err := tx.ExecContext(ctx, `UPDATE nodes SET synced_at = ? WHERE id NOT IN ('root', 'vault_root') AND COALESCE(synced_at, 0) = 0 AND id IN (SELECT id FROM src.nodes)`, ts); err != nil {
		return fmt.Errorf("tg.markPulledNodesSynced: %w", err)
	}
	return nil
}
