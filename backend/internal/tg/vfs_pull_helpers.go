package tg

import (
	"context"
	"database/sql"
	"strconv"
	"os"
	"strings"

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
	_, _ = dst.ExecContext(ctx, `DETACH DATABASE src;`)
	_, _ = dst.ExecContext(ctx, `PRAGMA foreign_keys = OFF;`)
	if _, err := dst.ExecContext(ctx, `ATTACH DATABASE ? AS src;`, srcPath); err != nil {
		_, _ = dst.ExecContext(context.Background(), `PRAGMA foreign_keys = ON;`)
		return 0, err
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
		return 0, err
	}
	var localDirty string
	_ = tx.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'dirty_normal'`).Scan(&localDirty)
	var existingLocal int
	_ = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE id != 'root'`).Scan(&existingLocal)

	if localDirty == "1" || existingLocal > 0 {
		// Finding #3: Safe LWW row-by-row merge by updated_at — never wipe unsent local edits.
		if err = mergeTableBlobs(ctx, tx); err != nil { return 0, err }
		if err = mergeTableNodes(ctx, tx); err != nil { return 0, err }
		if err = pruneRemotelyDeletedNodes(ctx, tx, localDirty == "1"); err != nil { return 0, err }
	} else {
		for _, q := range []string{
			`DELETE FROM nodes WHERE id != 'root'`,
			`DELETE FROM blobs`,
		} {
			if _, err = tx.ExecContext(ctx, q); err != nil {
				return 0, err
			}
		}
		if err = copyTableByCommonColumns(ctx, tx, "blobs"); err != nil { return 0, err }
		if err = copyTableByCommonColumns(ctx, tx, "nodes"); err != nil { return 0, err }
	}
	if _, err = tx.ExecContext(ctx, `INSERT OR REPLACE INTO meta SELECT key, value FROM src.meta WHERE key LIKE 'folder_color_%' OR key LIKE 'vault_%'`); err != nil { return 0, err }
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	tx = nil
	return countUserNodes(ctx, dst), nil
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
