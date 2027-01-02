package tg

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/config"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func checkSrcForwardCompat(ctx context.Context, tx *sql.Tx) error {
	var srcUserVer int
	if err := tx.QueryRowContext(ctx, `PRAGMA src.user_version;`).Scan(&srcUserVer); err != nil {
		return fmt.Errorf("tg.checkSrcForwardCompat: read src.user_version: %w", err)
	}
	if srcUserVer > vfs.CurrentSchemaVersion {
		return fmt.Errorf("%w: remote user_version=%d supported=%d", vfs.ErrVFSVersionTooNew, srcUserVer, vfs.CurrentSchemaVersion)
	}
	if !tableExistsInSchema(ctx, tx, "src", "meta") {
		return nil
	}
	var minReaderStr string
	err := tx.QueryRowContext(ctx, `SELECT value FROM src.meta WHERE key = 'min_reader_version' LIMIT 1`).Scan(&minReaderStr)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return fmt.Errorf("tg.checkSrcForwardCompat: read min_reader_version: %w", err)
	}
	minVer, pErr := strconv.Atoi(strings.TrimSpace(minReaderStr))
	if pErr != nil {
		return fmt.Errorf("%w: malformed remote min_reader_version=%q", vfs.ErrVFSVersionTooNew, minReaderStr)
	}
	if minVer > vfs.CurrentSchemaVersion {
		return fmt.Errorf("%w: remote min_reader_version=%d supported=%d", vfs.ErrVFSVersionTooNew, minVer, vfs.CurrentSchemaVersion)
	}
	return nil
}

func checkSrcIntegrity(ctx context.Context, tx *sql.Tx, opName string) error {
	var qc string
	if err := tx.QueryRowContext(ctx, `PRAGMA src.quick_check(1);`).Scan(&qc); err != nil {
		return fmt.Errorf("tg.%s: src integrity check error: %w", opName, err)
	}
	if qc != "ok" {
		return fmt.Errorf("tg.%s: src integrity check failed (%s)", opName, qc)
	}
	return nil
}

func privatePullTempDir() string {
	paths, err := config.ResolvePaths("")
	if err == nil && paths.DataDir != "" {
		dir := filepath.Join(paths.DataDir, "tmp")
		if os.MkdirAll(dir, 0o700) == nil {
			_ = os.Chmod(dir, 0o700)
			return dir
		}
	}
	return ""
}

func rotatePreRestoreBackup(mainPath string, raw []byte) error {
	bakPath := fmt.Sprintf("%s.pre-restore.%d.bak", mainPath, time.Now().UTC().UnixNano())
	if err := config.AtomicWriteFile(bakPath, raw, 0o600); err != nil {
		log.Printf("tg.backupMainDBFile: write %s failed: %v", bakPath, err)
		return fmt.Errorf("tg.backupMainDBFile: write %s: %w", bakPath, err)
	}
	dir := filepath.Dir(mainPath)
	prefix := filepath.Base(mainPath) + ".pre-restore."
	if entries, err := os.ReadDir(dir); err == nil {
		var baks []string
		for _, e := range entries {
			if !e.IsDir() && strings.HasPrefix(e.Name(), prefix) && strings.HasSuffix(e.Name(), ".bak") {
				baks = append(baks, filepath.Join(dir, e.Name()))
			}
		}
		sort.Strings(baks)
		for len(baks) > 3 {
			_ = os.Remove(baks[0])
			baks = baks[1:]
		}
	}
	return nil
}
