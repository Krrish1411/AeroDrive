package tg

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/config"
	"github.com/krrish1411/aerodrive/backend/internal/syncer"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func countUserNodes(ctx context.Context, db *sql.DB) int {
	var n int
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE id != 'root'`).Scan(&n)
	return n
}

func writeTempSQLiteAndCount(ctx context.Context, raw []byte) (int, string, error) {
	f, err := os.CreateTemp("", "ad-pull-*.db")
	if err != nil {
		return 0, "", err
	}
	tmpPath := f.Name()
	if _, err := f.Write(raw); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return 0, "", err
	}
	_ = f.Close()
	src, err := sql.Open("sqlite", tmpPath)
	if err != nil {
		_ = os.Remove(tmpPath)
		return 0, "", err
	}
	defer func() { _ = src.Close() }()
	return countUserNodes(ctx, src), tmpPath, nil
}

func restoreNormalSnapshot(ctx context.Context, dst *sql.DB, srcPath string) (int, error) {
	n, _, err := restoreNormalSnapshotWithConflicts(ctx, dst, srcPath)
	return n, err
}

func restoreNormalSnapshotWithConflicts(ctx context.Context, dst *sql.DB, srcPath string) (int, []syncer.Conflict, error) {
	_, _ = dst.ExecContext(ctx, `DETACH DATABASE src;`)
	_, _ = dst.ExecContext(ctx, `PRAGMA foreign_keys = OFF;`)
	if _, err := dst.ExecContext(ctx, `ATTACH DATABASE ? AS src;`, srcPath); err != nil {
		_, _ = dst.ExecContext(context.Background(), `PRAGMA foreign_keys = ON;`)
		return 0, nil, err
	}
	var tx *sql.Tx
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
		_, _ = dst.ExecContext(context.Background(), `DETACH DATABASE src;`)
		_, _ = dst.ExecContext(context.Background(), `PRAGMA foreign_keys = ON;`)
	}()

	var err error
	tx, err = dst.BeginTx(ctx, nil)
	if err != nil {
		return 0, nil, err
	}
	var qc string
	if err = tx.QueryRowContext(ctx, `PRAGMA src.quick_check(1);`).Scan(&qc); err != nil || qc != "ok" {
		return 0, nil, fmt.Errorf("tg.restoreNormalSnapshot: src integrity check failed (%s): %v", qc, err)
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
		// Finding #3: Safe LWW row-by-row merge by updated_at — never wipe unsent local edits.
		if conflicts, err = detectNodeMergeConflicts(ctx, tx, localDirty == "1"); err != nil { return 0, nil, err }
		if err = mergeTableBlobs(ctx, tx); err != nil { return 0, nil, err }
		if err = mergeTableNodes(ctx, tx); err != nil { return 0, nil, err }
		if err = mergeTableNodeProps(ctx, tx); err != nil { return 0, nil, err }
		if err = pruneRemotelyDeletedNodes(ctx, tx, localDirty == "1"); err != nil { return 0, nil, err }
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
		if err = copyTableByCommonColumns(ctx, tx, "blobs"); err != nil { return 0, nil, err }
		if err = copyTableByCommonColumns(ctx, tx, "nodes"); err != nil { return 0, nil, err }
		if tableExistsInSchema(ctx, tx, "src", "node_props") && tableExistsInSchema(ctx, tx, "main", "node_props") {
			if err = copyTableByCommonColumns(ctx, tx, "node_props"); err != nil { return 0, nil, err }
		}
	}
	if err = markPulledNodesSynced(ctx, tx, nowTS); err != nil { return 0, nil, err }
	if _, err = tx.ExecContext(ctx, `INSERT OR REPLACE INTO meta SELECT key, value FROM src.meta WHERE key LIKE 'folder_color_%' OR key LIKE 'vault_%'`); err != nil { return 0, nil, err }
	if srcEpoch > localEpoch {
		if _, err = tx.ExecContext(ctx, `INSERT OR REPLACE INTO meta (key, value) VALUES ('rollback_epoch', ?)`, strconv.FormatInt(srcEpoch, 10)); err != nil {
			return 0, nil, err
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT OR REPLACE INTO meta (key, value) VALUES ('last_pulled_normal_ts', ?)`, strconv.FormatInt(nowTS, 10)); err != nil {
		return 0, nil, err
	}
	if err = tx.Commit(); err != nil {
		return 0, nil, err
	}
	tx = nil
	return countUserNodes(ctx, dst), conflicts, nil
}

// replaceNormalSnapshotFull backs up the current Normal DB and performs a true full replace
// (blobs, nodes, node_props) for Time Machine rollback, preserving local channel/device meta.
func replaceNormalSnapshotFull(ctx context.Context, dst *sql.DB, srcPath string, restoreMeta map[string]string) (int, error) {
	if dst == nil {
		return 0, fmt.Errorf("tg.replaceNormalSnapshotFull: nil db")
	}
	if err := backupMainDBFile(ctx, dst); err != nil {
		return 0, fmt.Errorf("tg.replaceNormalSnapshotFull: backup: %w", err)
	}

	_, _ = dst.ExecContext(ctx, `DETACH DATABASE src;`)
	_, _ = dst.ExecContext(ctx, `PRAGMA foreign_keys = OFF;`)
	if _, err := dst.ExecContext(ctx, `ATTACH DATABASE ? AS src;`, srcPath); err != nil {
		_, _ = dst.ExecContext(context.Background(), `PRAGMA foreign_keys = ON;`)
		return 0, fmt.Errorf("tg.replaceNormalSnapshotFull: attach: %w", err)
	}
	var tx *sql.Tx
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
		_, _ = dst.ExecContext(context.Background(), `DETACH DATABASE src;`)
		_, _ = dst.ExecContext(context.Background(), `PRAGMA foreign_keys = ON;`)
	}()

	var err error
	tx, err = dst.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("tg.replaceNormalSnapshotFull: begin: %w", err)
	}
	var qc string
	if err = tx.QueryRowContext(ctx, `PRAGMA src.quick_check(1);`).Scan(&qc); err != nil || qc != "ok" {
		return 0, fmt.Errorf("tg.replaceNormalSnapshotFull: src integrity check failed (%s): %v", qc, err)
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
	if err = copyTableByCommonColumns(ctx, tx, "blobs"); err != nil { return 0, err }
	if err = copyTableByCommonColumns(ctx, tx, "nodes"); err != nil { return 0, err }
	if tableExistsInSchema(ctx, tx, "src", "node_props") && tableExistsInSchema(ctx, tx, "main", "node_props") {
		if err = copyTableByCommonColumns(ctx, tx, "node_props"); err != nil { return 0, err }
	}
	if _, err = tx.ExecContext(ctx, `INSERT OR REPLACE INTO meta SELECT key, value FROM src.meta WHERE key LIKE 'folder_color_%' OR key LIKE 'vault_%'`); err != nil {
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

func backupMainDBFile(ctx context.Context, db *sql.DB) error {
	if err := vfs.CheckpointWALTruncate(ctx, db); err != nil {
		return fmt.Errorf("tg.backupMainDBFile: checkpoint: %w", err)
	}
	rows, err := db.QueryContext(ctx, `PRAGMA database_list;`)
	if err != nil {
		return fmt.Errorf("tg.backupMainDBFile: database_list: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var mainPath string
	for rows.Next() {
		var seq int
		var name, file string
		if rows.Scan(&seq, &name, &file) == nil && name == "main" {
			mainPath = file
			break
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("tg.backupMainDBFile: database_list rows: %w", err)
	}
	if mainPath == "" || mainPath == ":memory:" {
		return nil
	}
	raw, err := os.ReadFile(mainPath)
	if err != nil {
		return fmt.Errorf("tg.backupMainDBFile: read %s: %w", mainPath, err)
	}
	if len(raw) == 0 {
		return nil
	}
	bakPath := mainPath + ".pre-restore.bak"
	if err := config.AtomicWriteFile(bakPath, raw, 0o600); err != nil {
		log.Printf("tg.backupMainDBFile: write %s failed: %v", bakPath, err)
		return fmt.Errorf("tg.backupMainDBFile: write %s: %w", bakPath, err)
	}
	return nil
}

func seedKeep3Meta(ctx context.Context, db *sql.DB, key string, cands []snapCandidate) {
	if len(cands) == 0 {
		return
	}
	limit := min(3, len(cands))
	parts := make([]string, 0, limit)
	for i := 0; i < limit; i++ {
		parts = append(parts, strconv.FormatInt(cands[i].msgID, 10))
	}
	_, _ = db.ExecContext(ctx, `INSERT OR REPLACE INTO meta (key, value) VALUES (?, ?)`, key, strings.Join(parts, ","))
}
