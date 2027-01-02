package tg

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/syncer"
)

func restoreNormalSnapshotWithConflicts(ctx context.Context, dst *sql.DB, srcPath string) (int, []syncer.Conflict, error) {
	conn, err := dst.Conn(ctx)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = conn.Close() }()

	_, _ = conn.ExecContext(ctx, `DETACH DATABASE src;`)
	_, _ = conn.ExecContext(ctx, `PRAGMA foreign_keys = OFF;`)
	if _, err := conn.ExecContext(ctx, `ATTACH DATABASE ? AS src;`, srcPath); err != nil {
		_, _ = conn.ExecContext(context.Background(), `PRAGMA foreign_keys = ON;`)
		return 0, nil, err
	}
	var tx *sql.Tx
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
		_, _ = conn.ExecContext(context.Background(), `DETACH DATABASE src;`)
		_, _ = conn.ExecContext(context.Background(), `PRAGMA foreign_keys = ON;`)
	}()

	tx, err = conn.BeginTx(ctx, nil)
	if err != nil {
		return 0, nil, err
	}
	if err = checkSrcIntegrity(ctx, tx, "restoreNormalSnapshot"); err != nil {
		return 0, nil, err
	}
	if err = checkSrcForwardCompat(ctx, tx); err != nil {
		return 0, nil, err
	}
	var localDirty string
	if qErr := tx.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'dirty_normal'`).Scan(&localDirty); qErr != nil && qErr != sql.ErrNoRows {
		return 0, nil, fmt.Errorf("tg.restoreNormalSnapshot: read dirty_normal: %w", qErr)
	}
	var existingLocal int
	if qErr := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE id != 'root'`).Scan(&existingLocal); qErr != nil {
		return 0, nil, fmt.Errorf("tg.restoreNormalSnapshot: count local nodes: %w", qErr)
	}
	var localEpochStr, srcEpochStr string
	_ = tx.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'rollback_epoch'`).Scan(&localEpochStr)
	_ = tx.QueryRowContext(ctx, `SELECT value FROM src.meta WHERE key = 'rollback_epoch'`).Scan(&srcEpochStr)
	localEpoch, _ := strconv.ParseInt(strings.TrimSpace(localEpochStr), 10, 64)
	srcEpoch, _ := strconv.ParseInt(strings.TrimSpace(srcEpochStr), 10, 64)

	nowTS := time.Now().Unix()
	var conflicts []syncer.Conflict
	if srcEpoch <= localEpoch && (localDirty == "1" || existingLocal > 0) {
		if conflicts, err = detectNodeMergeConflicts(ctx, tx, localDirty == "1"); err != nil {
			return 0, nil, err
		}
		if err = mergeTableBlobs(ctx, tx); err != nil {
			return 0, nil, err
		}
		if err = mergeTableNodes(ctx, tx); err != nil {
			return 0, nil, err
		}
		if err = mergeTableNodeProps(ctx, tx); err != nil {
			return 0, nil, err
		}
		if err = pruneRemotelyDeletedNodes(ctx, tx, localDirty == "1"); err != nil {
			return 0, nil, err
		}
	} else {
		for _, q := range []string{
			`DELETE FROM node_props`,
			`DELETE FROM nodes WHERE id != 'root'`,
			`DELETE FROM blobs`,
		} {
			if _, err = tx.ExecContext(ctx, q); err != nil {
				return 0, nil, err
			}
		}
		if err = copyTableByCommonColumns(ctx, tx, "blobs"); err != nil {
			return 0, nil, err
		}
		if err = copyTableByCommonColumns(ctx, tx, "nodes"); err != nil {
			return 0, nil, err
		}
		if tableExistsInSchema(ctx, tx, "src", "node_props") && tableExistsInSchema(ctx, tx, "main", "node_props") {
			if err = copyTableByCommonColumns(ctx, tx, "node_props"); err != nil {
				return 0, nil, err
			}
		}
	}
	if err = markPulledNodesSynced(ctx, tx, nowTS); err != nil {
		return 0, nil, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT OR REPLACE INTO meta SELECT key, value FROM src.meta WHERE key LIKE 'folder_color_%'`); err != nil {
		return 0, nil, err
	}
	if srcEpoch > localEpoch {
		if _, err = tx.ExecContext(ctx, `INSERT OR REPLACE INTO meta (key, value) VALUES ('rollback_epoch', ?)`, strconv.FormatInt(srcEpoch, 10)); err != nil {
			return 0, nil, err
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT OR REPLACE INTO meta (key, value) VALUES ('last_pulled_normal_ts', ?)`, strconv.FormatInt(nowTS, 10)); err != nil {
		return 0, nil, err
	}
	var restored int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE id != 'root'`).Scan(&restored); err != nil {
		return 0, nil, fmt.Errorf("tg.restoreNormalSnapshot: count restored: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return 0, nil, err
	}
	tx = nil
	return restored, conflicts, nil
}

func replaceNormalSnapshotFull(ctx context.Context, dst *sql.DB, srcPath string, restoreMeta map[string]string) (int, error) {
	if dst == nil {
		return 0, fmt.Errorf("tg.replaceNormalSnapshotFull: nil db")
	}
	if err := backupMainDBFile(ctx, dst); err != nil {
		return 0, fmt.Errorf("tg.replaceNormalSnapshotFull: backup: %w", err)
	}
	conn, err := dst.Conn(ctx)
	if err != nil {
		return 0, fmt.Errorf("tg.replaceNormalSnapshotFull: conn: %w", err)
	}
	defer func() { _ = conn.Close() }()

	_, _ = conn.ExecContext(ctx, `DETACH DATABASE src;`)
	_, _ = conn.ExecContext(ctx, `PRAGMA foreign_keys = OFF;`)
	if _, err := conn.ExecContext(ctx, `ATTACH DATABASE ? AS src;`, srcPath); err != nil {
		_, _ = conn.ExecContext(context.Background(), `PRAGMA foreign_keys = ON;`)
		return 0, fmt.Errorf("tg.replaceNormalSnapshotFull: attach: %w", err)
	}
	var tx *sql.Tx
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
		_, _ = conn.ExecContext(context.Background(), `DETACH DATABASE src;`)
		_, _ = conn.ExecContext(context.Background(), `PRAGMA foreign_keys = ON;`)
	}()

	tx, err = conn.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("tg.replaceNormalSnapshotFull: begin: %w", err)
	}
	if err = checkSrcIntegrity(ctx, tx, "replaceNormalSnapshotFull"); err != nil {
		return 0, err
	}
	if err = checkSrcForwardCompat(ctx, tx); err != nil {
		return 0, err
	}
	var localEpochStr, srcEpochStr string
	_ = tx.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'rollback_epoch'`).Scan(&localEpochStr)
	_ = tx.QueryRowContext(ctx, `SELECT value FROM src.meta WHERE key = 'rollback_epoch'`).Scan(&srcEpochStr)
	localEpoch, _ := strconv.ParseInt(strings.TrimSpace(localEpochStr), 10, 64)
	srcEpoch, _ := strconv.ParseInt(strings.TrimSpace(srcEpochStr), 10, 64)
	nextEpoch := max(localEpoch, srcEpoch) + 1
	for _, q := range []string{
		`DELETE FROM node_props`,
		`DELETE FROM nodes WHERE id != 'root'`,
		`DELETE FROM blobs`,
	} {
		if _, err = tx.ExecContext(ctx, q); err != nil {
			return 0, fmt.Errorf("tg.replaceNormalSnapshotFull: clear: %w", err)
		}
	}
	if err = copyTableByCommonColumns(ctx, tx, "blobs"); err != nil {
		return 0, err
	}
	if err = copyTableByCommonColumns(ctx, tx, "nodes"); err != nil {
		return 0, err
	}
	if tableExistsInSchema(ctx, tx, "src", "node_props") && tableExistsInSchema(ctx, tx, "main", "node_props") {
		if err = copyTableByCommonColumns(ctx, tx, "node_props"); err != nil {
			return 0, err
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT OR REPLACE INTO meta SELECT key, value FROM src.meta WHERE key LIKE 'folder_color_%'`); err != nil {
		return 0, fmt.Errorf("tg.replaceNormalSnapshotFull: meta: %w", err)
	}
	if _, err = tx.ExecContext(ctx, `INSERT OR REPLACE INTO meta (key, value) VALUES ('rollback_epoch', ?)`, strconv.FormatInt(nextEpoch, 10)); err != nil {
		return 0, fmt.Errorf("tg.replaceNormalSnapshotFull: rollback_epoch: %w", err)
	}
	if _, err = tx.ExecContext(ctx, `INSERT OR REPLACE INTO meta (key, value) VALUES ('last_pulled_normal_ts', ?)`, strconv.FormatInt(time.Now().Unix(), 10)); err != nil {
		return 0, fmt.Errorf("tg.replaceNormalSnapshotFull: last_pulled_normal_ts: %w", err)
	}
	var restored int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE id NOT IN ('root', 'vault_root')`).Scan(&restored); err != nil {
		return 0, fmt.Errorf("tg.replaceNormalSnapshotFull: count restored: %w", err)
	}
	until := strconv.FormatInt(time.Now().Add(2*time.Minute).Unix(), 10)
	atomicMeta := map[string]string{
		"last_synced_node_count":  strconv.Itoa(restored),
		"allow_bulk_drop_until":   until,
		"restore_override_normal": "1",
		"dirty_normal":            "1",
	}
	if restored > 0 {
		atomicMeta["has_ever_synced_non_empty"] = "1"
	}
	for k, v := range restoreMeta {
		atomicMeta[k] = v
	}
	for k, v := range atomicMeta {
		if _, err = tx.ExecContext(ctx, `INSERT OR REPLACE INTO meta (key, value) VALUES (?, ?)`, k, v); err != nil {
			return 0, fmt.Errorf("tg.replaceNormalSnapshotFull: meta %s: %w", k, err)
		}
	}
	if err = tx.Commit(); err != nil {
		return 0, fmt.Errorf("tg.replaceNormalSnapshotFull: commit: %w", err)
	}
	tx = nil
	return restored, nil
}
