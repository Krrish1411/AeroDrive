package vfs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	MetaLastSyncedNodeCount = "last_synced_node_count"
	MetaAllowBulkDropUntil  = "allow_bulk_drop_until"
	SuddenDropMinNodes      = 10
	SuddenDropMaxRatio      = 0.50
)

var (
	ErrVFSIntegrityFailed = errors.New("ERR_VFS_INTEGRITY_FAILED")
	ErrVFSSuddenDrop      = errors.New("ERR_VFS_SUDDEN_DROP")
)

// IntegrityReport summarizes the pre-upload SQLite health and sudden-drop check.
type IntegrityReport struct {
	QuickCheckOK    bool
	CurrentNodes    int
	LastSyncedNodes int
	DropRatio       float64
	BlockedReason   string
}

// CheckPreUploadIntegrity runs PRAGMA quick_check and rejects unexpected >50% node drops
// unless AllowExplicitBulkDrop has granted a temporary override window.
func CheckPreUploadIntegrity(ctx context.Context, db *sql.DB) (IntegrityReport, error) {
	if db == nil {
		return IntegrityReport{BlockedReason: "nil_db"}, fmt.Errorf("%w: db is nil", ErrVFSIntegrityFailed)
	}

	var status string
	if err := db.QueryRowContext(ctx, `PRAGMA quick_check;`).Scan(&status); err != nil {
		return IntegrityReport{BlockedReason: "sqlite_quick_check_error"}, fmt.Errorf("%w: quick_check error: %v", ErrVFSIntegrityFailed, err)
	}
	if strings.ToLower(strings.TrimSpace(status)) != "ok" {
		return IntegrityReport{QuickCheckOK: false, BlockedReason: "sqlite_quick_check_failed"}, fmt.Errorf("%w: quick_check=%q", ErrVFSIntegrityFailed, status)
	}

	var currentNodes int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE id != 'root' AND id != 'vault_root'`).Scan(&currentNodes); err != nil {
		return IntegrityReport{QuickCheckOK: true, BlockedReason: "node_count_error"}, fmt.Errorf("%w: count nodes: %v", ErrVFSIntegrityFailed, err)
	}

	lastSynced := readMetaInt64(ctx, db, MetaLastSyncedNodeCount)
	allowUntil := readMetaInt64(ctx, db, MetaAllowBulkDropUntil)

	report := IntegrityReport{
		QuickCheckOK:    true,
		CurrentNodes:    currentNodes,
		LastSyncedNodes: int(lastSynced),
	}

	if int(lastSynced) >= SuddenDropMinNodes && currentNodes < int(lastSynced) {
		dropRatio := float64(int(lastSynced)-currentNodes) / float64(lastSynced)
		report.DropRatio = dropRatio
		if dropRatio > SuddenDropMaxRatio && time.Now().Unix() > allowUntil {
			report.BlockedReason = "unexpected_node_drop"
			return report, fmt.Errorf("%w: nodes dropped from %d to %d (%.0f%%)", ErrVFSSuddenDrop, lastSynced, currentNodes, dropRatio*100)
		}
	}

	return report, nil
}

// RecordLastSyncedNodeCount stores the last successfully uploaded non-root node count.
func RecordLastSyncedNodeCount(ctx context.Context, db *sql.DB, count int) error {
	if db == nil {
		return nil
	}
	if count < 0 {
		count = 0
	}
	const q = `INSERT INTO meta(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`
	if _, err := db.ExecContext(ctx, q, MetaLastSyncedNodeCount, strconv.Itoa(count)); err != nil {
		return fmt.Errorf("vfs.recordLastSyncedNodeCount: %w", err)
	}
	return nil
}

// AllowExplicitBulkDrop grants a temporary window where intentional bulk deletes may pass the sudden-drop guard.
func AllowExplicitBulkDrop(ctx context.Context, db *sql.DB, window time.Duration) error {
	if db == nil {
		return nil
	}
	if window <= 0 {
		window = 2 * time.Minute
	}
	until := time.Now().Add(window).Unix()
	const q = `INSERT INTO meta(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`
	if _, err := db.ExecContext(ctx, q, MetaAllowBulkDropUntil, strconv.FormatInt(until, 10)); err != nil {
		return fmt.Errorf("vfs.allowExplicitBulkDrop: %w", err)
	}
	return nil
}

// MarkDriveDirtyDB atomically sets dirty_<drive>='1' and increments dirty_<drive>_gen in a transaction.
func MarkDriveDirtyDB(ctx context.Context, db *sql.DB, drive string) error {
	if db == nil {
		return nil
	}
	if drive == "" {
		drive = "normal"
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("vfs.markDriveDirtyDB(%s) begin: %w", drive, err)
	}
	defer func() { _ = tx.Rollback() }()
	flagKey := "dirty_" + drive
	genKey := "dirty_" + drive + "_gen"
	if _, err := tx.ExecContext(ctx, `INSERT INTO meta(key, value) VALUES(?, '1') ON CONFLICT(key) DO UPDATE SET value = '1'`, flagKey); err != nil {
		return fmt.Errorf("vfs.markDriveDirtyDB(%s) flag: %w", drive, err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO meta(key, value) VALUES(?, '1') ON CONFLICT(key) DO UPDATE SET value = CAST(value AS INTEGER) + 1`, genKey); err != nil {
		return fmt.Errorf("vfs.markDriveDirtyDB(%s) gen: %w", drive, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("vfs.markDriveDirtyDB(%s) commit: %w", drive, err)
	}
	return nil
}

func readMetaInt64(ctx context.Context, db *sql.DB, key string) int64 {
	var raw string
	if err := db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, key).Scan(&raw); err != nil {
		return 0
	}
	v, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil {
		return 0
	}
	return v
}
