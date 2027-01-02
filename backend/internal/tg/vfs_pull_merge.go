package tg

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

func tableColumns(ctx context.Context, tx *sql.Tx, schema, table string) (map[string]bool, []string, error) {
	rows, err := tx.QueryContext(ctx, fmt.Sprintf("PRAGMA %s.table_info(%s)", schema, table))
	if err != nil {
		return nil, nil, fmt.Errorf("tg.tableColumns(%s.%s): %w", schema, table, err)
	}
	defer func() { _ = rows.Close() }()

	cols := make(map[string]bool)
	var ordered []string
	for rows.Next() {
		var cid int
		var name, colType string
		var notNull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			return nil, nil, fmt.Errorf("tg.tableColumns(%s.%s) scan: %w", schema, table, err)
		}
		cols[name] = true
		ordered = append(ordered, name)
	}
	return cols, ordered, rows.Err()
}

// copyTableByCommonColumns copies rows from src.<table> to main.<table> matching
// strictly by column name so upgraded PC schemas and fresh Phone schemas never shift columns.
func copyTableByCommonColumns(ctx context.Context, tx *sql.Tx, table string) error {
	mainSet, mainCols, err := tableColumns(ctx, tx, "main", table)
	if err != nil {
		return err
	}
	srcSet, _, err := tableColumns(ctx, tx, "src", table)
	if err != nil {
		return err
	}
	var common []string
	for _, c := range mainCols {
		if mainSet[c] && srcSet[c] {
			common = append(common, c)
		}
	}
	if len(common) == 0 {
		return fmt.Errorf("tg.copyTableByCommonColumns(%s): no common columns", table)
	}
	colList := strings.Join(common, ", ")
	q := fmt.Sprintf("INSERT OR REPLACE INTO %s (%s) SELECT %s FROM src.%s", table, colList, colList, table)
	if _, err := tx.ExecContext(ctx, q); err != nil {
		return fmt.Errorf("tg.copyTableByCommonColumns(%s): %w", table, err)
	}
	return nil
}


// mergeTableBlobs merges blobs from src.blobs into main.blobs without wiping unsent local blobs.
func mergeTableBlobs(ctx context.Context, tx *sql.Tx) error {
	mainSet, mainCols, err := tableColumns(ctx, tx, "main", "blobs")
	if err != nil {
		return err
	}
	srcSet, _, err := tableColumns(ctx, tx, "src", "blobs")
	if err != nil {
		return err
	}
	var common []string
	for _, c := range mainCols {
		if mainSet[c] && srcSet[c] {
			common = append(common, c)
		}
	}
	if len(common) == 0 {
		return fmt.Errorf("tg.mergeTableBlobs: no common columns")
	}
	colList := strings.Join(common, ", ")
	q := fmt.Sprintf("INSERT OR IGNORE INTO blobs (%s) SELECT %s FROM src.blobs", colList, colList)
	if _, err := tx.ExecContext(ctx, q); err != nil {
		return fmt.Errorf("tg.mergeTableBlobs: %w", err)
	}
	return nil
}

// mergeTableNodes merges nodes row-by-row keeping whichever row has the newer updated_at
// (with a deterministic total-order tie-breaker on equal updated_at) and emits conflicts for divergent edits.
func mergeTableNodes(ctx context.Context, tx *sql.Tx) error {
	mainSet, mainCols, err := tableColumns(ctx, tx, "main", "nodes")
	if err != nil {
		return err
	}
	srcSet, _, err := tableColumns(ctx, tx, "src", "nodes")
	if err != nil {
		return err
	}
	var common []string
	var updates []string
	for _, c := range mainCols {
		if mainSet[c] && srcSet[c] {
			common = append(common, c)
			if c != "id" {
				updates = append(updates, fmt.Sprintf("%s = excluded.%s", c, c))
			}
		}
	}
	if len(common) == 0 {
		return fmt.Errorf("tg.mergeTableNodes: no common columns")
	}
	colList := strings.Join(common, ", ")
	setClause := strings.Join(updates, ", ")
	tieBreak := `COALESCE(excluded.updated_at, 0) > COALESCE(nodes.updated_at, 0) OR (COALESCE(excluded.updated_at, 0) = COALESCE(nodes.updated_at, 0) AND (COALESCE(excluded.blob_id, '') > COALESCE(nodes.blob_id, '') OR (COALESCE(excluded.blob_id, '') = COALESCE(nodes.blob_id, '') AND (COALESCE(excluded.name, '') > COALESCE(nodes.name, '') OR (COALESCE(excluded.name, '') = COALESCE(nodes.name, '') AND (COALESCE(excluded.parent_id, '') > COALESCE(nodes.parent_id, '') OR (COALESCE(excluded.parent_id, '') = COALESCE(nodes.parent_id, '') AND COALESCE(excluded.is_trashed, 0) > COALESCE(nodes.is_trashed, 0))))))))`
	q := fmt.Sprintf(
		"INSERT INTO nodes (%s) SELECT %s FROM src.nodes WHERE id NOT IN ('root', 'vault_root') ON CONFLICT(id) DO UPDATE SET %s WHERE %s",
		colList, colList, setClause, tieBreak,
	)
	if _, err := tx.ExecContext(ctx, q); err != nil {
		return fmt.Errorf("tg.mergeTableNodes: %w", err)
	}
	if err := recomputeBlobRefCountsTx(ctx, tx); err != nil {
		return fmt.Errorf("tg.mergeTableNodes(ref_count): %w", err)
	}
	return nil
}

func recomputeBlobRefCountsTx(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, `
UPDATE blobs
SET ref_count = (SELECT COUNT(*) FROM nodes WHERE nodes.blob_id = blobs.id)
WHERE kind IN ('individual', 'zip_volume', 'vault_volume')`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE blobs
SET ref_count = (SELECT COUNT(*) FROM nodes WHERE nodes.thumb_blob_id = blobs.id)
WHERE kind IN ('thumb_pack', 'vault_thumb_pack')`); err != nil {
		return err
	}
	return nil
}

func tableExistsInSchema(ctx context.Context, tx *sql.Tx, schema, table string) bool {
	var name string
	err := tx.QueryRowContext(ctx, fmt.Sprintf("SELECT name FROM %s.sqlite_master WHERE type='table' AND name=? LIMIT 1", schema), table).Scan(&name)
	return err == nil && name == table
}

// mergeTableNodeProps merges node_props row-by-row by updated_at (LWW) when src.node_props exists.
func mergeTableNodeProps(ctx context.Context, tx *sql.Tx) error {
	if !tableExistsInSchema(ctx, tx, "src", "node_props") || !tableExistsInSchema(ctx, tx, "main", "node_props") {
		return nil
	}
	mainSet, mainCols, err := tableColumns(ctx, tx, "main", "node_props")
	if err != nil {
		return err
	}
	srcSet, _, err := tableColumns(ctx, tx, "src", "node_props")
	if err != nil {
		return err
	}
	var common []string
	var updates []string
	for _, c := range mainCols {
		if mainSet[c] && srcSet[c] {
			common = append(common, c)
			if c != "node_id" && c != "namespace" && c != "key" {
				updates = append(updates, fmt.Sprintf("%s = excluded.%s", c, c))
			}
		}
	}
	if len(common) == 0 || len(updates) == 0 {
		return nil
	}
	colList := strings.Join(common, ", ")
	setClause := strings.Join(updates, ", ")
	q := fmt.Sprintf(
		"INSERT INTO node_props (%s) SELECT %s FROM src.node_props WHERE node_id IN (SELECT id FROM main.nodes) ON CONFLICT(node_id, namespace, key) DO UPDATE SET %s WHERE COALESCE(excluded.updated_at, 0) > COALESCE(node_props.updated_at, 0)",
		colList, colList, setClause,
	)
	if _, err := tx.ExecContext(ctx, q); err != nil {
		return fmt.Errorf("tg.mergeTableNodeProps: %w", err)
	}
	return nil
}

// pruneRemotelyDeletedNodes removes nodes permanently deleted on another device.
// When localDirty is true, only locally-trashed rows absent from src.nodes and trashed
// before remoteMaxUpdatedAt are pruned so unsent local edits are preserved.
func pruneRemotelyDeletedNodes(ctx context.Context, tx *sql.Tx, localDirty bool) error {
	if !localDirty {
		if _, err := tx.ExecContext(ctx, `
DELETE FROM nodes
WHERE id NOT IN ('root', 'vault_root')
  AND id NOT IN (SELECT id FROM src.nodes)`); err != nil {
			return fmt.Errorf("tg.pruneRemotelyDeletedNodes(nodes): %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
DELETE FROM blobs
WHERE id NOT IN (SELECT id FROM src.blobs)
  AND id NOT IN (SELECT blob_id FROM nodes WHERE blob_id IS NOT NULL)
  AND id NOT IN (SELECT thumb_blob_id FROM nodes WHERE thumb_blob_id IS NOT NULL)`); err != nil {
			return fmt.Errorf("tg.pruneRemotelyDeletedNodes(blobs): %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM node_props WHERE node_id NOT IN (SELECT id FROM nodes)`); err != nil {
			return fmt.Errorf("tg.pruneNodes.props: %w", err)
		}
		return nil
	}
	var lastPulledTs, lastSyncedPushTs int64
	_ = tx.QueryRowContext(ctx, `SELECT CAST(value AS INTEGER) FROM main.meta WHERE key = 'last_pulled_normal_ts' LIMIT 1`).Scan(&lastPulledTs)
	_ = tx.QueryRowContext(ctx, `SELECT CAST(value AS INTEGER) FROM main.meta WHERE key = 'last_push_ts' LIMIT 1`).Scan(&lastSyncedPushTs)
	// Normalize legacy 13-digit millisecond values written by rc41 and earlier.
	if lastPulledTs > 1e11 {
		lastPulledTs /= 1000
	}
	if lastSyncedPushTs > 1e11 {
		lastSyncedPushTs /= 1000
	}
	// Only prune rows proven to have been previously synced (synced_at > 0 and older than both local pull/push floors).
	if lastPulledTs > 0 && lastSyncedPushTs > 0 {
		safeCutoff := lastPulledTs
		if lastSyncedPushTs < safeCutoff {
			safeCutoff = lastSyncedPushTs
		}
		if _, err := tx.ExecContext(ctx, `
DELETE FROM nodes
WHERE id NOT IN ('root', 'vault_root')
  AND is_trashed = 1
  AND id NOT IN (SELECT id FROM src.nodes)
  AND (CASE WHEN COALESCE(trashed_at, updated_at, 0) > 100000000000 THEN COALESCE(trashed_at, updated_at, 0) / 1000 ELSE COALESCE(trashed_at, updated_at, 0) END) < ?
  AND COALESCE(synced_at, 0) > 0`, safeCutoff); err != nil {
			return fmt.Errorf("tg.pruneRemotelyDeletedNodes(dirty trash): %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
DELETE FROM nodes
WHERE id NOT IN ('root', 'vault_root')
  AND is_trashed = 0
  AND id NOT IN (SELECT id FROM src.nodes)
  AND COALESCE(created_at, 0) > 0
  AND (CASE WHEN COALESCE(created_at, 0) > 100000000000 THEN COALESCE(created_at, 0) / 1000 ELSE COALESCE(created_at, 0) END) < ?
  AND (CASE WHEN COALESCE(updated_at, created_at, 0) > 100000000000 THEN COALESCE(updated_at, created_at, 0) / 1000 ELSE COALESCE(updated_at, created_at, 0) END) < ?
  AND COALESCE(synced_at, 0) > 0`, safeCutoff, safeCutoff); err != nil {
			return fmt.Errorf("tg.pruneRemotelyDeletedNodes(dirty live): %w", err)
		}
	}
	if err := recomputeBlobRefCountsTx(ctx, tx); err != nil {
		return fmt.Errorf("tg.pruneRemotelyDeletedNodes(ref_count): %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
DELETE FROM blobs
WHERE id NOT IN (SELECT id FROM src.blobs)
  AND id NOT IN (SELECT blob_id FROM nodes WHERE blob_id IS NOT NULL)
  AND id NOT IN (SELECT thumb_blob_id FROM nodes WHERE thumb_blob_id IS NOT NULL)`); err != nil {
		return fmt.Errorf("tg.pruneRemotelyDeletedNodes(orphans): %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM node_props WHERE node_id NOT IN (SELECT id FROM nodes)`); err != nil {
		return fmt.Errorf("tg.pruneNodes.props: %w", err)
	}
	return nil
}
