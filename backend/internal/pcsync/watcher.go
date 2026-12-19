package pcsync

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/google/uuid"
)

const DefaultSettleDuration = 2 * time.Second

var ErrFolderNotFound = errors.New("ERR_SYNC_FOLDER_NOT_FOUND")

// SyncFolder represents a persisted row in normal_vfs.db sync_folders.
type SyncFolder struct {
	ID             string `json:"id"`
	LocalPath      string `json:"local_path"`
	RemoteFolderID string `json:"remote_folder_id"`
	Drive          string `json:"drive"`
	Enabled        bool   `json:"enabled"`
	LastScanAt     int64  `json:"last_scan_at"`
}

// ShouldIgnorePath returns true for hidden/temp/VCS/partial-download paths.
func ShouldIgnorePath(path string) bool {
	slashed := filepath.ToSlash(path)
	for _, seg := range strings.Split(slashed, "/") {
		if seg == ".git" || seg == "node_modules" {
			return true
		}
	}
	base := filepath.Base(path)
	lower := strings.ToLower(base)
	if base == ".DS_Store" || base == "Thumbs.db" || strings.HasPrefix(base, "~$") {
		return true
	}
	for _, ext := range []string{".tmp", ".crdownload", ".part"} {
		if strings.HasSuffix(lower, ext) {
			return true
		}
	}
	return false
}

// FolderWatcher watches local directories recursively via fsnotify with a 2s write-settle check.
type FolderWatcher struct {
	db      *sql.DB
	watcher *fsnotify.Watcher
	settle  time.Duration
	onReady func(folder SyncFolder, filePath string)

	mu      sync.Mutex
	timers  map[string]*time.Timer
	folders []SyncFolder
	stopCh  chan struct{}
}

// NewFolderWatcher constructs a FolderWatcher backed by normal_vfs.db sync_folders.
func NewFolderWatcher(db *sql.DB, settle time.Duration, onReady func(folder SyncFolder, filePath string)) (*FolderWatcher, error) {
	if settle <= 0 {
		settle = DefaultSettleDuration
	}
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, fmt.Errorf("pcsync.newWatcher: %w", err)
	}
	return &FolderWatcher{
		db:      db,
		watcher: w,
		settle:  settle,
		onReady: onReady,
		timers:  make(map[string]*time.Timer),
		stopCh:  make(chan struct{}),
	}, nil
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

// AddFolder persists a watched folder and adds its directory tree to fsnotify.
func (fw *FolderWatcher) AddFolder(ctx context.Context, localPath, remoteFolderID, drive string) (SyncFolder, error) {
	absPath, err := filepath.Abs(localPath)
	if err != nil {
		return SyncFolder{}, fmt.Errorf("pcsync.addFolder: abs: %w", err)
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
		LocalPath:      absPath,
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
	fw.folders = append(fw.folders, f)
	fw.mu.Unlock()
	_ = fw.watchTree(absPath)
	return f, nil
}

// RemoveFolder deletes a sync_folders row by ID.
func (fw *FolderWatcher) RemoveFolder(ctx context.Context, id string) error {
	res, err := fw.db.ExecContext(ctx, `DELETE FROM sync_folders WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("pcsync.removeFolder: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrFolderNotFound
	}
	fw.mu.Lock()
	next := make([]SyncFolder, 0, len(fw.folders))
	for _, f := range fw.folders {
		if f.ID != id {
			next = append(next, f)
		}
	}
	fw.folders = next
	fw.mu.Unlock()
	return nil
}

// ScanNow walks all configured folders and queues non-ignored files through the settle check.
func (fw *FolderWatcher) ScanNow(ctx context.Context) (int, error) {
	folders, err := fw.ListFolders(ctx)
	if err != nil {
		return 0, err
	}
	queued := 0
	for _, f := range folders {
		if !f.Enabled {
			continue
		}
		_ = filepath.WalkDir(f.LocalPath, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if ShouldIgnorePath(p) {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if !d.IsDir() {
				fw.scheduleSettle(f, p)
				queued++
			}
			return nil
		})
		_, _ = fw.db.ExecContext(ctx, `UPDATE sync_folders SET last_scan_at = ? WHERE id = ?`, time.Now().Unix(), f.ID)
	}
	return queued, nil
}

// Start processes fsnotify events until Close is called.
func (fw *FolderWatcher) Start() {
	go func() {
		for {
			select {
			case <-fw.stopCh:
				return
			case ev, ok := <-fw.watcher.Events:
				if !ok {
					return
				}
				if ShouldIgnorePath(ev.Name) {
					continue
				}
				if ev.Op&(fsnotify.Create|fsnotify.Write) == 0 {
					continue
				}
				if info, err := os.Stat(ev.Name); err == nil && info.IsDir() {
					_ = fw.watchTree(ev.Name)
					continue
				}
				if f, ok := fw.matchFolder(ev.Name); ok {
					fw.scheduleSettle(f, ev.Name)
				}
			case _, ok := <-fw.watcher.Errors:
				if !ok {
					return
				}
			}
		}
	}()
}

// Close stops all settle timers and closes the fsnotify watcher.
func (fw *FolderWatcher) Close() error {
	fw.mu.Lock()
	for k, t := range fw.timers {
		t.Stop()
		delete(fw.timers, k)
	}
	fw.mu.Unlock()
	close(fw.stopCh)
	return fw.watcher.Close()
}

func (fw *FolderWatcher) watchTree(root string) error {
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		if ShouldIgnorePath(p) {
			return filepath.SkipDir
		}
		return fw.watcher.Add(p)
	})
}

func (fw *FolderWatcher) matchFolder(filePath string) (SyncFolder, bool) {
	fw.mu.Lock()
	defer fw.mu.Unlock()
	for _, f := range fw.folders {
		if strings.HasPrefix(filePath, f.LocalPath+string(filepath.Separator)) || filePath == f.LocalPath {
			return f, true
		}
	}
	return SyncFolder{}, false
}

func (fw *FolderWatcher) scheduleSettle(folder SyncFolder, filePath string) {
	info, err := os.Stat(filePath)
	if err != nil {
		return
	}
	prevSize := info.Size()
	prevMod := info.ModTime()

	fw.mu.Lock()
	if t := fw.timers[filePath]; t != nil {
		t.Stop()
	}
	fw.timers[filePath] = time.AfterFunc(fw.settle, func() {
		fw.mu.Lock()
		delete(fw.timers, filePath)
		fw.mu.Unlock()
		cur, err := os.Stat(filePath)
		if err != nil || cur.IsDir() {
			return
		}
		if cur.Size() != prevSize || !cur.ModTime().Equal(prevMod) {
			fw.scheduleSettle(folder, filePath)
			return
		}
		if fw.onReady != nil {
			fw.onReady(folder, filePath)
		}
	})
	fw.mu.Unlock()
}
