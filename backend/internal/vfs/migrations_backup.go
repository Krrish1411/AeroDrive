package vfs

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

func shouldBackupBeforeMigration(ctx context.Context, db *sql.DB, userVer int) bool {
	if userVer >= CurrentSchemaVersion {
		return false
	}
	if userVer > 0 {
		return true
	}
	// userVer == 0: still back up if a legacy non-empty nodes table exists.
	var hasNodes int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'nodes'`).Scan(&hasNodes); err != nil || hasNodes == 0 {
		return false
	}
	var rowCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes LIMIT 1`).Scan(&rowCount); err != nil {
		return false
	}
	return rowCount > 0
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
	stamp := time.Now().UTC().Format("20060102T150405.000000000Z")
	bakPath := fmt.Sprintf("%s.pre-v%d-%s.bak", mainPath, fromVer, stamp)
	if err := streamCopyFileAtomic(src, bakPath, 0o600); err != nil {
		log.Printf("vfs.migration: backup %s failed: %v", bakPath, err)
		return err
	}
	dir := filepath.Dir(mainPath)
	prefix := filepath.Base(mainPath) + ".pre-v"
	if entries, err := os.ReadDir(dir); err == nil {
		type bakFile struct {
			path    string
			modTime time.Time
		}
		var baks []bakFile
		for _, e := range entries {
			if !e.IsDir() && strings.HasPrefix(e.Name(), prefix) && strings.HasSuffix(e.Name(), ".bak") {
				fi, fErr := e.Info()
				if fErr != nil {
					continue
				}
				baks = append(baks, bakFile{path: filepath.Join(dir, e.Name()), modTime: fi.ModTime()})
			}
		}
		sort.Slice(baks, func(i, j int) bool {
			if !baks[i].modTime.Equal(baks[j].modTime) {
				return baks[i].modTime.Before(baks[j].modTime)
			}
			return baks[i].path < baks[j].path
		})
		for len(baks) > 2 {
			_ = os.Remove(baks[0].path)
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
