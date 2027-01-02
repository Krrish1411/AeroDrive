package vfs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

type columnMigration struct {
	name string
	ddl  string
}

var nodeAdditiveColumns = []columnMigration{
	{name: "color", ddl: `ALTER TABLE nodes ADD COLUMN color TEXT NOT NULL DEFAULT ''`},
	{name: "ext_json", ddl: `ALTER TABLE nodes ADD COLUMN ext_json TEXT NOT NULL DEFAULT '{}'`},
	{name: "rev", ddl: `ALTER TABLE nodes ADD COLUMN rev INTEGER NOT NULL DEFAULT 1`},
	{name: "updated_by_device", ddl: `ALTER TABLE nodes ADD COLUMN updated_by_device TEXT NOT NULL DEFAULT ''`},
	{name: "synced_at", ddl: `ALTER TABLE nodes ADD COLUMN synced_at INTEGER NOT NULL DEFAULT 0`},
}

// ReadSchemaInfo reads PRAGMA user_version and meta.min_reader_version without modifying db.
func ReadSchemaInfo(ctx context.Context, db *sql.DB) (userVersion int, minReaderVersion int, err error) {
	if err := db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&userVersion); err != nil {
		return 0, 0, fmt.Errorf("vfs.readSchemaInfo: user_version: %w", err)
	}

	var hasMeta int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'meta'`).Scan(&hasMeta); err != nil {
		return userVersion, 0, fmt.Errorf("vfs.readSchemaInfo: check meta table: %w", err)
	}
	if hasMeta == 0 {
		return userVersion, 0, nil
	}

	var minReaderStr string
	err = db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'min_reader_version'`).Scan(&minReaderStr)
	if errors.Is(err, sql.ErrNoRows) {
		return userVersion, 0, nil
	}
	if err != nil {
		return userVersion, 0, fmt.Errorf("vfs.readSchemaInfo: min_reader_version: %w", err)
	}
	parsed, pErr := strconv.Atoi(strings.TrimSpace(minReaderStr))
	if pErr != nil {
		return userVersion, 0, fmt.Errorf("vfs.readSchemaInfo: parse min_reader_version %q: %w", minReaderStr, pErr)
	}
	return userVersion, parsed, nil
}

func applySchemaVersioned(ctx context.Context, db *sql.DB) error {
	userVer, err := checkForwardCompat(ctx, db)
	if err != nil {
		return err
	}
	if userVer > 0 && userVer < CurrentSchemaVersion {
		if err := backupDBBeforeMigration(ctx, db, userVer); err != nil {
			return fmt.Errorf("vfs.applySchema: pre-migration backup failed: %w", err)
		}
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("vfs.applySchema: begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, schemaDDL); err != nil {
		return fmt.Errorf("vfs.applySchema: exec ddl: %w", err)
	}

	if err := ensureNodeColumnsTx(ctx, tx); err != nil {
		return err
	}
	if userVer < CurrentSchemaVersion {
		if _, err := tx.ExecContext(ctx, `UPDATE nodes SET category = 'other' WHERE node_type = 'zip_folder' AND category = 'archive'`); err != nil {
			return fmt.Errorf("vfs.applySchema: backfill zip_folder category: %w", err)
		}
	}

	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", CurrentSchemaVersion)); err != nil {
		return fmt.Errorf("vfs.applySchema: set user_version: %w", err)
	}

	const upsertMeta = `INSERT INTO meta(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`
	if _, err := tx.ExecContext(ctx, upsertMeta, "schema_version", strconv.Itoa(CurrentSchemaVersion)); err != nil {
		return fmt.Errorf("vfs.applySchema: set schema_version: %w", err)
	}
	if _, err := tx.ExecContext(ctx, upsertMeta, "min_reader_version", strconv.Itoa(MinReaderVersion)); err != nil {
		return fmt.Errorf("vfs.applySchema: set min_reader_version: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("vfs.applySchema: commit: %w", err)
	}
	return nil
}

func checkForwardCompat(ctx context.Context, db *sql.DB) (int, error) {
	var userVer int
	if err := db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&userVer); err != nil {
		return 0, fmt.Errorf("vfs.applySchema: read user_version: %w", err)
	}
	if userVer > CurrentSchemaVersion {
		return userVer, fmt.Errorf("%w: db user_version=%d supported=%d", ErrVFSVersionTooNew, userVer, CurrentSchemaVersion)
	}

	var hasMeta int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'meta'`).Scan(&hasMeta); err != nil {
		return userVer, fmt.Errorf("vfs.checkForwardCompat: check meta table: %w", err)
	}
	if hasMeta > 0 {
		var minReaderStr string
		err := db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'min_reader_version'`).Scan(&minReaderStr)
		if err != nil && err != sql.ErrNoRows {
			return userVer, fmt.Errorf("vfs.checkForwardCompat: read min_reader_version: %w", err)
		}
		if err == nil {
			minVer, pErr := strconv.Atoi(strings.TrimSpace(minReaderStr))
			if pErr != nil {
				return userVer, fmt.Errorf("%w: malformed min_reader_version=%q", ErrVFSVersionTooNew, minReaderStr)
			}
			if minVer > CurrentSchemaVersion {
				return userVer, fmt.Errorf("%w: db min_reader_version=%d supported=%d", ErrVFSVersionTooNew, minVer, CurrentSchemaVersion)
			}
		}
	}
	return userVer, nil
}

func ensureNodeColumnsTx(ctx context.Context, db *sql.Tx) error {
	rows, err := db.QueryContext(ctx, `PRAGMA table_info(nodes)`)
	if err != nil {
		return fmt.Errorf("vfs.applySchema: table_info(nodes): %w", err)
	}
	existing := make(map[string]bool)
	for rows.Next() {
		var cid int
		var name, colType string
		var notNull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			_ = rows.Close()
			return fmt.Errorf("vfs.applySchema: scan table_info(nodes): %w", err)
		}
		existing[name] = true
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("vfs.applySchema: rows table_info(nodes): %w", err)
	}
	_ = rows.Close()

	for _, col := range nodeAdditiveColumns {
		if existing[col.name] {
			continue
		}
		if _, err := db.ExecContext(ctx, col.ddl); err != nil {
			return fmt.Errorf("vfs.applySchema: add column %s: %w", col.name, err)
		}
	}
	return nil
}

func backupDBBeforeMigration(ctx context.Context, db *sql.DB, fromVer int) error {
	if err := CheckpointWALTruncate(ctx, db); err != nil {
		log.Printf("vfs.migration: wal_checkpoint before backup failed: %v", err)
		return err
	}
	rows, err := db.QueryContext(ctx, `PRAGMA database_list;`)
	if err != nil {
		return err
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
		return err
	}
	if mainPath == "" || mainPath == ":memory:" {
		return nil
	}
	src, err := os.Open(mainPath)
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }()
	info, err := src.Stat()
	if err != nil {
		return err
	}
	if info.Size() == 0 {
		return nil
	}
	bakPath := fmt.Sprintf("%s.pre-v%d.bak", mainPath, fromVer)
	if err := streamCopyFileAtomic(src, bakPath, 0o600); err != nil {
		log.Printf("vfs.migration: backup %s failed: %v", bakPath, err)
		return err
	}
	dir := filepath.Dir(mainPath)
	prefix := filepath.Base(mainPath) + ".pre-v"
	if entries, err := os.ReadDir(dir); err == nil {
		var baks []string
		for _, e := range entries {
			if !e.IsDir() && strings.HasPrefix(e.Name(), prefix) && strings.HasSuffix(e.Name(), ".bak") {
				baks = append(baks, filepath.Join(dir, e.Name()))
			}
		}
		sort.Slice(baks, func(i, j int) bool {
			vi := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(baks[i]), prefix), ".bak")
			vj := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(baks[j]), prefix), ".bak")
			ni, ei := strconv.Atoi(vi)
			nj, ej := strconv.Atoi(vj)
			if ei == nil && ej == nil {
				return ni < nj
			}
			return baks[i] < baks[j]
		})
		for len(baks) > 2 {
			_ = os.Remove(baks[0])
			baks = baks[1:]
		}
	}
	return nil
}

func streamCopyFileAtomic(src io.Reader, dstPath string, perm os.FileMode) error {
	dir := filepath.Dir(dstPath)
	tmp, err := os.CreateTemp(dir, ".bak-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := io.Copy(tmp, src); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}
