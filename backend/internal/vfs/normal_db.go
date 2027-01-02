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

// NormalDB manages the on-disk WAL SQLite database for the Normal Drive.
type NormalDB struct {
	path string
	db   *sql.DB
}

// OpenNormalDB opens (or creates) normal_vfs.db with WAL mode and a ~4 MB page cache cap.
func OpenNormalDB(ctx context.Context, dbPath string) (*NormalDB, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		return nil, fmt.Errorf("vfs.openNormalDB: mkdir: %w", err)
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("vfs.openNormalDB: sql.Open: %w", err)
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
			return nil, fmt.Errorf("vfs.openNormalDB: %s: %w", p, err)
		}
	}

	if err := ApplySchema(ctx, db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("vfs.openNormalDB: %w", err)
	}
	if err := SeedRootNode(ctx, db, NormalRootID, NormalRootName); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("vfs.openNormalDB: %w", err)
	}

	return &NormalDB{path: dbPath, db: db}, nil
}

// DB returns the underlying *sql.DB handle.
func (n *NormalDB) DB() *sql.DB {
	return n.db
}

// Path returns the filesystem path of normal_vfs.db.
func (n *NormalDB) Path() string {
	return n.path
}

// Close flushes WAL checkpoints where possible and closes normal_vfs.db.
func (n *NormalDB) Close() error {
	if n == nil || n.db == nil {
		return nil
	}
	cpCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	if err := CheckpointWALTruncate(cpCtx, n.db); err != nil {
		log.Printf("vfs.normalDB.close: wal checkpoint: %v", err)
	}
	cancel()
	EvictDBWriteMu(n.db)
	if err := n.db.Close(); err != nil {
		return fmt.Errorf("vfs.normalDB.close: %w", err)
	}
	return nil
}
