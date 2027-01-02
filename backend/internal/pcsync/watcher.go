package pcsync

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/fsnotify/fsnotify"
)

const (
	DefaultSettleDuration = 2 * time.Second
	DefaultRemoveDebounce = 250 * time.Millisecond
)

var ErrFolderNotFound = errors.New("ERR_SYNC_FOLDER_NOT_FOUND")

// FolderWatcher watches local directories recursively via fsnotify with a 2s write-settle check.
type FolderWatcher struct {
	db      *sql.DB
	watcher *fsnotify.Watcher
	settle         time.Duration
	removeDebounce time.Duration
	onReady        func(folder SyncFolder, filePath string)
	onDirReady     func(folder SyncFolder, dirPath string)
	onRemove        func(folder SyncFolder, removedPath string)
	onRootMissing   func(folder SyncFolder)
	onFolderRemoved    func(folderID string)
	mountPointProvider func() string

	mu                sync.Mutex
	cbWg              sync.WaitGroup
	timers            map[string]*time.Timer
	removeTimers      map[string]*time.Timer
	inFlightCallbacks int
	folders           []SyncFolder
	closed            bool
	stopCh            chan struct{}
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
		db:             db,
		watcher:        w,
		settle:         settle,
		removeDebounce: DefaultRemoveDebounce,
		onReady:        onReady,
		timers:         make(map[string]*time.Timer),
		removeTimers:   make(map[string]*time.Timer),
		stopCh:         make(chan struct{}),
	}, nil
}

// SetOnDirReady registers an optional callback invoked for non-ignored subdirectories during scan/watch.
func (fw *FolderWatcher) SetOnDirReady(fn func(folder SyncFolder, dirPath string)) {
	fw.mu.Lock()
	fw.onDirReady = fn
	fw.mu.Unlock()
}

// SetOnRootMissing registers a callback invoked when a watched root directory is deleted or unmounted.
func (fw *FolderWatcher) SetOnRootMissing(fn func(folder SyncFolder)) {
	fw.mu.Lock()
	fw.onRootMissing = fn
	fw.mu.Unlock()
}

// SetOnFolderRemoved registers a callback invoked when a watched folder is removed.
func (fw *FolderWatcher) SetOnFolderRemoved(fn func(folderID string)) {
	fw.mu.Lock()
	fw.onFolderRemoved = fn
	fw.mu.Unlock()
}
// SetMountPointProvider registers a getter returning the active FUSE mount point (if any).
func (fw *FolderWatcher) SetMountPointProvider(fn func() string) {
	fw.mu.Lock()
	fw.mountPointProvider = fn
	fw.mu.Unlock()
}

// SetOnRemove registers an optional callback invoked after a debounced local delete/rename-away.
func (fw *FolderWatcher) SetOnRemove(fn func(folder SyncFolder, removedPath string)) {
	fw.mu.Lock()
	fw.onRemove = fn
	fw.mu.Unlock()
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
		rootInfo, rootErr := os.Stat(f.LocalPath)
		rootDev, hasRootDev := uint64(0), false
		if rootErr == nil {
			rootDev, hasRootDev = fileDeviceID(rootInfo)
		}
		_ = filepath.WalkDir(f.LocalPath, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.Type()&fs.ModeSymlink != 0 {
				return nil
			}
			if ShouldIgnorePath(p) {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if hasRootDev && p != f.LocalPath {
				if info, iErr := d.Info(); iErr == nil {
					if dev, ok := fileDeviceID(info); ok && dev != rootDev {
						if d.IsDir() {
							return filepath.SkipDir
						}
						return nil
					}
				}
			}
			if d.IsDir() {
				if p != f.LocalPath {
					fw.mu.Lock()
					fn := fw.onDirReady
					fw.mu.Unlock()
					if fn != nil {
						fn(f, p)
					}
				}
				return nil
			}
			fw.scheduleSettle(f, p)
			queued++
			return nil
		})
		_, _ = fw.db.ExecContext(ctx, `UPDATE sync_folders SET last_scan_at = ? WHERE id = ?`, time.Now().Unix(), f.ID)
	}
	return queued, nil
}

// LoadAndWatch hydrates persisted sync_folders rows into memory and watches each enabled tree.
func (fw *FolderWatcher) LoadAndWatch(ctx context.Context) error {
	folders, err := fw.ListFolders(ctx)
	if err != nil {
		return err
	}
	fw.mu.Lock()
	fw.folders = folders
	fw.mu.Unlock()
	for _, f := range folders {
		if f.Enabled {
			_ = fw.watchTree(f.LocalPath)
		}
	}
	return nil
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
				if ev.Op&(fsnotify.Remove|fsnotify.Rename) != 0 {
					if f, ok := fw.matchFolder(ev.Name); ok {
						if ev.Name == f.LocalPath {
							fw.mu.Lock()
							fn := fw.onRootMissing
							fw.mu.Unlock()
							if fn != nil {
								fn(f)
							}
						} else {
							fw.scheduleRemove(f, ev.Name)
						}
					}
					if ev.Op&(fsnotify.Create|fsnotify.Write) == 0 {
						continue
					}
				}
				if ev.Op&(fsnotify.Create|fsnotify.Write) == 0 {
					continue
				}
				if li, lErr := os.Lstat(ev.Name); lErr == nil && li.Mode()&os.ModeSymlink != 0 {
					continue
				}
				info, err := os.Stat(ev.Name)
				if err != nil {
					if errors.Is(err, os.ErrNotExist) {
						continue
					}
				} else if info.IsDir() {
					_ = fw.watchTree(ev.Name)
					if f, ok := fw.matchFolder(ev.Name); ok && ev.Name != f.LocalPath {
						fw.mu.Lock()
						fn := fw.onDirReady
						fw.mu.Unlock()
						if fn != nil {
							fn(f, ev.Name)
						}
					}
					continue
				}
				if f, ok := fw.matchFolder(ev.Name); ok {
					fw.scheduleSettle(f, ev.Name)
				}
			case wErr, ok := <-fw.watcher.Errors:
				if !ok {
					return
				}
				if wErr != nil {
					if errors.Is(wErr, syscall.ENOSPC) {
						log.Printf("pcsync: inotify watch limit reached (ENOSPC): %v", wErr)
					} else {
						log.Printf("pcsync: watcher error: %v", wErr)
					}
				}
			}
		}
	}()
}

// Close stops all settle timers and closes the fsnotify watcher idempotently.
func (fw *FolderWatcher) Close() error {
	fw.mu.Lock()
	if fw.closed {
		fw.mu.Unlock()
		return nil
	}
	fw.closed = true
	for k, t := range fw.timers {
		t.Stop()
		delete(fw.timers, k)
	}
	for k, t := range fw.removeTimers {
		t.Stop()
		delete(fw.removeTimers, k)
	}
	fw.mu.Unlock()
	close(fw.stopCh)
	err := fw.watcher.Close()
	fw.cbWg.Wait()
	return err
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
