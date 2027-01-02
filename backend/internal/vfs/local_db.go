package vfs

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"
)

const localDBSchemaVersion = 1

func checkLocalForwardCompat(userVer int) error {
	if userVer > localDBSchemaVersion {
		return fmt.Errorf("vfs.localDB: %w: db user_version=%d supported=%d", ErrVFSVersionTooNew, userVer, localDBSchemaVersion)
	}
	return nil
}

const localSchemaDDL = `
CREATE TABLE IF NOT EXISTS transfer_jobs (
    id TEXT PRIMARY KEY,
    direction TEXT NOT NULL CHECK(direction IN ('upload','download','repack')),
    drive TEXT NOT NULL CHECK(drive IN ('normal','vault')),
    node_id TEXT,
    display_name TEXT NOT NULL,
    dest_path TEXT,
    total_bytes INTEGER NOT NULL,
    done_bytes INTEGER NOT NULL DEFAULT 0,
    flushed_bytes INTEGER NOT NULL DEFAULT 0,
    status TEXT NOT NULL CHECK(status IN ('queued','running','paused','completed','failed','cancelled')),
    error_msg TEXT,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS sync_folders (
    id TEXT PRIMARY KEY,
    local_path TEXT NOT NULL UNIQUE,
    remote_folder_id TEXT NOT NULL,
    drive TEXT NOT NULL CHECK(drive IN ('normal','vault')),
    enabled INTEGER NOT NULL DEFAULT 1,
    last_scan_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS pending_tg_deletes (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    channel_id INTEGER NOT NULL,
    message_id INTEGER NOT NULL,
    created_at INTEGER NOT NULL,
    attempts INTEGER NOT NULL DEFAULT 0,
    last_error TEXT NOT NULL DEFAULT '',
    UNIQUE(channel_id, message_id)
);

CREATE TABLE IF NOT EXISTS sync_folder_files (
    folder_id TEXT NOT NULL,
    rel_path TEXT NOT NULL,
    size_bytes INTEGER NOT NULL,
    mtime_unix INTEGER NOT NULL,
    node_id TEXT NOT NULL,
    synced_at INTEGER NOT NULL,
    PRIMARY KEY (folder_id, rel_path)
);

CREATE TABLE IF NOT EXISTS sync_folder_modes (
    folder_id TEXT PRIMARY KEY,
    sync_mode TEXT NOT NULL DEFAULT 'individual'
);
`

// LocalDB manages the device-local WAL SQLite database (never uploaded to Telegram).
type LocalDB struct {
	path string
	db   *sql.DB
}

// OpenLocalDB opens (or creates) local_state.db with WAL mode and a ~4 MB page cache cap.
func OpenLocalDB(ctx context.Context, dbPath string) (*LocalDB, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		return nil, fmt.Errorf("vfs.openLocalDB: mkdir: %w", err)
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("vfs.openLocalDB: sql.Open: %w", err)
	}
	db.SetMaxOpenConns(1)

	pragmas := []string{
		"PRAGMA journal_mode=WAL;",
		"PRAGMA synchronous=NORMAL;",
		"PRAGMA foreign_keys=ON;",
		"PRAGMA busy_timeout=5000;",
		"PRAGMA cache_size=-4000;",
		"PRAGMA temp_store=MEMORY;",
	}
	for _, p := range pragmas {
		if _, err := db.ExecContext(ctx, p); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("vfs.openLocalDB: %s: %w", p, err)
		}
	}

	// M-L02: Check forward-compatibility BEFORE applying any DDL.
	var userVer int
	if err := db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&userVer); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("vfs.openLocalDB: read user_version: %w", err)
	}
	if fcErr := checkLocalForwardCompat(userVer); fcErr != nil {
		_ = db.Close()
		return nil, fcErr
	}
	if _, err := db.ExecContext(ctx, localSchemaDDL); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("vfs.openLocalDB: schema: %w", err)
	}
	if err := migratePendingTGDeletesCols(ctx, db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("vfs.openLocalDB: migrate pending_tg_deletes: %w", err)
	}
	if userVer < localDBSchemaVersion {
		if _, err := db.ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version = %d`, localDBSchemaVersion)); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("vfs.openLocalDB: set user_version: %w", err)
		}
	}

	return &LocalDB{path: dbPath, db: db}, nil
}

// DB returns the underlying *sql.DB handle.
func (l *LocalDB) DB() *sql.DB {
	if l == nil {
		return nil
	}
	return l.db
}

// Path returns the filesystem path of local_state.db.
func (l *LocalDB) Path() string {
	if l == nil {
		return ""
	}
	return l.path
}

// Close checkpoints WAL and closes local_state.db.
func (l *LocalDB) Close() error {
	if l == nil || l.db == nil {
		return nil
	}
	cpCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	if err := CheckpointWALTruncate(cpCtx, l.db); err != nil {
		log.Printf("vfs.localDB.close: wal checkpoint: %v", err)
	}
	cancel()
	EvictDBWriteMu(l.db)
	if err := l.db.Close(); err != nil {
		return fmt.Errorf("vfs.localDB.close: %w", err)
	}
	return nil
}

func migratePendingTGDeletesCols(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, `PRAGMA table_info(pending_tg_deletes)`)
	if err != nil {
		return err
	}
	cols := make(map[string]bool)
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull, pk int
		var dflt sql.NullString
		if rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk) == nil {
			cols[name] = true
		}
	}
	_ = rows.Close()
	if !cols["attempts"] {
		if _, err := db.ExecContext(ctx, `ALTER TABLE pending_tg_deletes ADD COLUMN attempts INTEGER NOT NULL DEFAULT 0`); err != nil {
			return err
		}
	}
	if !cols["last_error"] {
		if _, err := db.ExecContext(ctx, `ALTER TABLE pending_tg_deletes ADD COLUMN last_error TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	return nil
}

var resetLocalStateHooks []func()

// RegisterResetLocalStateHook registers a callback invoked after ResetLocalStateData commits.
func RegisterResetLocalStateHook(fn func()) {
	if fn != nil {
		resetLocalStateHooks = append(resetLocalStateHooks, fn)
	}
}

// ResetLocalStateData clears transient transfer_jobs and pending_tg_deletes without removing sync_folders.
func ResetLocalStateData(ctx context.Context, db *sql.DB) error {
	if db == nil {
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("vfs.resetLocalStateData: begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	for _, s := range []string{`DELETE FROM transfer_jobs`, `DELETE FROM pending_tg_deletes`} {
		if _, err := tx.ExecContext(ctx, s); err != nil {
			return fmt.Errorf("vfs.resetLocalStateData: exec %q: %w", s, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("vfs.resetLocalStateData: commit: %w", err)
	}
	for _, fn := range resetLocalStateHooks {
		fn()
	}
	return nil
}
