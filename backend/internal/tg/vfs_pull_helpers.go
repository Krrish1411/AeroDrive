package tg

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func countUserNodesChecked(ctx context.Context, db *sql.DB) (int, error) {
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE id != 'root'`).Scan(&n); err != nil {
		return 0, fmt.Errorf("tg.countUserNodes: %w", err)
	}
	return n, nil
}

func countUserNodes(ctx context.Context, db *sql.DB) int {
	n, _ := countUserNodesChecked(ctx, db)
	return n
}

func writeTempSQLiteAndCount(ctx context.Context, raw []byte) (int, string, error) {
	f, err := os.CreateTemp(privatePullTempDir(), "ad-pull-*.db")
	if err != nil {
		return 0, "", err
	}
	tmpPath := f.Name()
	_ = os.Chmod(tmpPath, 0o600)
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
	n, cErr := countUserNodesChecked(ctx, src)
	if cErr != nil {
		_ = os.Remove(tmpPath)
		return 0, "", cErr
	}
	return n, tmpPath, nil
}

func restoreNormalSnapshot(ctx context.Context, dst *sql.DB, srcPath string) (int, error) {
	n, _, err := restoreNormalSnapshotWithConflicts(ctx, dst, srcPath)
	return n, err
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
	return rotatePreRestoreBackup(mainPath, raw)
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
