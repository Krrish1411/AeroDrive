package pcsync

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
)

// SyncFolder represents a persisted row in local_state.db sync_folders.
type SyncFolder struct {
	ID             string `json:"id"`
	LocalPath      string `json:"local_path"`
	RemoteFolderID string `json:"remote_folder_id"`
	Drive          string `json:"drive"`
	Enabled        bool   `json:"enabled"`
	LastScanAt     int64  `json:"last_scan_at"`
}

// ListFolders returns all configured sync_folders rows.
func (fw *FolderWatcher) ListFolders(ctx context.Context) ([]SyncFolder, error) {
	rows, err := fw.db.QueryContext(ctx, `
SELECT id, local_path, remote_folder_id, drive, enabled, last_scan_at
FROM sync_folders ORDER BY local_path ASC`)
	if err != nil {
		return nil, fmt.Errorf("pcsync.listFolders: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]SyncFolder, 0)
	for rows.Next() {
		var f SyncFolder
		var en int64
		if err := rows.Scan(&f.ID, &f.LocalPath, &f.RemoteFolderID, &f.Drive, &en, &f.LastScanAt); err != nil {
			return nil, fmt.Errorf("pcsync.listFolders: scan: %w", err)
		}
		f.Enabled = en != 0
		out = append(out, f)
	}
	return out, rows.Err()
}

// FolderPaths returns the local paths of all configured sync_folders rows.
func (fw *FolderWatcher) FolderPaths(ctx context.Context) []string {
	if fw == nil {
		return nil
	}
	folders, err := fw.ListFolders(ctx)
	if err != nil {
		return nil
	}
	paths := make([]string, 0, len(folders))
	for _, f := range folders {
		paths = append(paths, f.LocalPath)
	}
	return paths
}

// AddFolder persists a watched folder and adds its directory tree to fsnotify.
func (fw *FolderWatcher) AddFolder(ctx context.Context, localPath, remoteFolderID, drive string) (SyncFolder, error) {
	absPath, err := filepath.Abs(localPath)
	if err != nil {
		return SyncFolder{}, fmt.Errorf("pcsync.addFolder: abs: %w", err)
	}
	if li, lErr := os.Lstat(absPath); lErr != nil {
		return SyncFolder{}, fmt.Errorf("pcsync.addFolder: lstat: %w", lErr)
	} else if li.Mode()&os.ModeSymlink != 0 || !li.IsDir() {
		return SyncFolder{}, fmt.Errorf("pcsync.addFolder: path must be a real directory")
	}
	realPath, rErr := filepath.EvalSymlinks(absPath)
	if rErr != nil {
		return SyncFolder{}, fmt.Errorf("pcsync.addFolder: eval symlinks: %w", rErr)
	}
	fw.mu.Lock()
	mpFn := fw.mountPointProvider
	fw.mu.Unlock()
	if mpFn != nil {
		if mp := strings.TrimSpace(mpFn()); mp != "" {
			mpReal, mErr := filepath.EvalSymlinks(mp)
			if mErr != nil {
				mpReal = filepath.Clean(mp)
			}
			sep := string(filepath.Separator)
			if realPath == mpReal || strings.HasPrefix(realPath, mpReal+sep) || strings.HasPrefix(mpReal, realPath+sep) {
				return SyncFolder{}, fmt.Errorf("ERR_FUSE_MOUNT_OVERLAP: cannot sync folder overlapping AeroDrive mount %s", mp)
			}
		}
	}
	if existing, lErr := fw.ListFolders(ctx); lErr == nil {
		for _, ex := range existing {
			exReal, eErr := filepath.EvalSymlinks(ex.LocalPath)
			if eErr != nil {
				exReal = ex.LocalPath
			}
			if realPath == exReal || strings.HasPrefix(realPath, exReal+string(filepath.Separator)) || strings.HasPrefix(exReal, realPath+string(filepath.Separator)) {
				return SyncFolder{}, fmt.Errorf("ERR_OVERLAPPING_SYNC_FOLDER: overlaps with %s", ex.LocalPath)
			}
		}
	}
	if drive != "vault" {
		drive = "normal"
	}
	if remoteFolderID == "" {
		if drive == "vault" {
			remoteFolderID = "vault_root"
		} else {
			remoteFolderID = "root"
		}
	}

	f := SyncFolder{
		ID:             uuid.NewString(),
		LocalPath:      realPath,
		RemoteFolderID: remoteFolderID,
		Drive:          drive,
		Enabled:        true,
	}
	if _, err := fw.db.ExecContext(ctx, `
INSERT INTO sync_folders (id, local_path, remote_folder_id, drive, enabled, last_scan_at)
VALUES (?, ?, ?, ?, 1, 0)`, f.ID, f.LocalPath, f.RemoteFolderID, f.Drive); err != nil {
		return SyncFolder{}, fmt.Errorf("pcsync.addFolder: insert: %w", err)
	}

	fw.mu.Lock()
	closed := fw.closed
	if !closed {
		fw.folders = append(fw.folders, f)
	}
	fw.mu.Unlock()
	if !closed {
		if wErr := fw.watchTree(realPath); wErr != nil {
			_, _ = fw.db.ExecContext(ctx, `DELETE FROM sync_folders WHERE id = ?`, f.ID)
			fw.mu.Lock()
			filtered := fw.folders[:0]
			for _, ex := range fw.folders {
				if ex.ID != f.ID {
					filtered = append(filtered, ex)
				}
			}
			fw.folders = filtered
			fw.mu.Unlock()
			return SyncFolder{}, fmt.Errorf("pcsync.addFolder: watch: %w", wErr)
		}
	}
	return f, nil
}

// RemoveFolder deletes a sync_folders row, stops timers/watches, and cleans folder state.
func (fw *FolderWatcher) RemoveFolder(ctx context.Context, id string) error {
	var removedPath string
	fw.mu.Lock()
	for _, f := range fw.folders {
		if f.ID == id {
			removedPath = f.LocalPath
			break
		}
	}
	fw.mu.Unlock()
	res, err := fw.db.ExecContext(ctx, `DELETE FROM sync_folders WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("pcsync.removeFolder: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrFolderNotFound
	}
	_, _ = fw.db.ExecContext(ctx, `DELETE FROM sync_folder_files WHERE folder_id = ?`, id)
	_, _ = fw.db.ExecContext(ctx, `DELETE FROM sync_folder_modes WHERE folder_id = ?`, id)
	fw.mu.Lock()
	next := make([]SyncFolder, 0, len(fw.folders))
	for _, f := range fw.folders {
		if f.ID != id {
			next = append(next, f)
		}
	}
	fw.folders = next
	if removedPath != "" {
		prefix := removedPath + string(filepath.Separator)
		for k, t := range fw.timers {
			if k == removedPath || strings.HasPrefix(k, prefix) {
				t.Stop()
				delete(fw.timers, k)
			}
		}
		for k, t := range fw.removeTimers {
			if k == removedPath || strings.HasPrefix(k, prefix) {
				t.Stop()
				delete(fw.removeTimers, k)
			}
		}
	}
	onRemoved := fw.onFolderRemoved
	fw.mu.Unlock()
	if removedPath != "" && fw.watcher != nil {
		prefix := removedPath + string(filepath.Separator)
		for _, wp := range fw.watcher.WatchList() {
			if wp == removedPath || strings.HasPrefix(wp, prefix) {
				_ = fw.watcher.Remove(wp)
			}
		}
	}
	if onRemoved != nil {
		onRemoved(id)
	}
	return nil
}

// ClearAllWatches stops all active folder watches/timers and clears sync_folders tables.
func (fw *FolderWatcher) ClearAllWatches(ctx context.Context) {
	if fw == nil {
		return
	}
	fw.mu.Lock()
	ids := make([]string, 0, len(fw.folders))
	for _, f := range fw.folders {
		ids = append(ids, f.ID)
	}
	fw.mu.Unlock()
	for _, id := range ids {
		_ = fw.RemoveFolder(ctx, id)
	}
	if fw.db != nil {
		_, _ = fw.db.ExecContext(ctx, `DELETE FROM sync_folder_files`)
		_, _ = fw.db.ExecContext(ctx, `DELETE FROM sync_folder_modes`)
		_, _ = fw.db.ExecContext(ctx, `DELETE FROM sync_folders`)
	}
}
