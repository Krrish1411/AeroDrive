package pcsync

import (
	"context"
	"fmt"
	"log"
	"time"
)

// ClearFolderState deletes tracked file and mode rows for folderID.
func (u *SyncUploader) ClearFolderState(ctx context.Context, folderID string) {
	if u == nil || u.db == nil || folderID == "" {
		return
	}
	if _, err := u.db.ExecContext(ctx, `DELETE FROM sync_folder_files WHERE folder_id = ?`, folderID); err != nil {
		log.Printf("pcsync: clear sync_folder_files (%s): %v", folderID, err)
	}
	if _, err := u.db.ExecContext(ctx, `DELETE FROM sync_folder_modes WHERE folder_id = ?`, folderID); err != nil {
		log.Printf("pcsync: clear sync_folder_modes (%s): %v", folderID, err)
	}
}

func (u *SyncUploader) ensureTables(ctx context.Context) {
	if u.db == nil {
		return
	}
	_, _ = u.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS sync_folder_files (
	folder_id TEXT NOT NULL,
	rel_path TEXT NOT NULL,
	size_bytes INTEGER NOT NULL,
	mtime_unix INTEGER NOT NULL,
	node_id TEXT NOT NULL,
	synced_at INTEGER NOT NULL,
	PRIMARY KEY (folder_id, rel_path)
)`)
	_, _ = u.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS sync_folder_modes (
	folder_id TEXT PRIMARY KEY,
	sync_mode TEXT NOT NULL DEFAULT 'individual'
)`)
}

// GetSyncMode returns the configured sync mode for a folder ("individual" by default).
func (u *SyncUploader) GetSyncMode(ctx context.Context, folderID string) string {
	if u.db == nil || folderID == "" {
		return SyncModeIndividual
	}
	var mode string
	if err := u.db.QueryRowContext(ctx, `SELECT sync_mode FROM sync_folder_modes WHERE folder_id = ?`, folderID).Scan(&mode); err == nil {
		if mode == SyncModeInitialBundle {
			return SyncModeInitialBundle
		}
	}
	return SyncModeIndividual
}

// SetSyncMode persists the sync mode for a watched folder.
func (u *SyncUploader) SetSyncMode(ctx context.Context, folderID, mode string) error {
	if u.db == nil {
		return fmt.Errorf("pcsync.setSyncMode: nil db")
	}
	if mode != SyncModeInitialBundle {
		mode = SyncModeIndividual
	}
	_, err := u.db.ExecContext(ctx, `
INSERT INTO sync_folder_modes (folder_id, sync_mode) VALUES (?, ?)
ON CONFLICT(folder_id) DO UPDATE SET sync_mode = excluded.sync_mode`, folderID, mode)
	return err
}

func (u *SyncUploader) isAlreadySynced(ctx context.Context, folderID, relPath string, size, mtime int64) bool {
	if u.db == nil {
		return false
	}
	var prevSize, prevMtime int64
	err := u.db.QueryRowContext(ctx, `
SELECT size_bytes, mtime_unix FROM sync_folder_files WHERE folder_id = ? AND rel_path = ?`, folderID, relPath).Scan(&prevSize, &prevMtime)
	return err == nil && prevSize == size && prevMtime == mtime
}

func (u *SyncUploader) recordSynced(ctx context.Context, folderID, relPath string, size, mtime int64, nodeID string) error {
	if u.db == nil {
		return nil
	}
	_, err := u.db.ExecContext(ctx, `
INSERT INTO sync_folder_files (folder_id, rel_path, size_bytes, mtime_unix, node_id, synced_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(folder_id, rel_path) DO UPDATE SET
	size_bytes = excluded.size_bytes,
	mtime_unix = excluded.mtime_unix,
	node_id = excluded.node_id,
	synced_at = excluded.synced_at`, folderID, relPath, size, mtime, nodeID, time.Now().Unix())
	return err
}
