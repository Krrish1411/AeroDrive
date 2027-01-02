package pcsync

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (fw *FolderWatcher) scheduleSettle(folder SyncFolder, filePath string) {
	info, err := os.Lstat(filePath)
	if err != nil || info.Mode()&os.ModeSymlink != 0 {
		return
	}
	prevSize := info.Size()
	prevMod := info.ModTime()

	fw.mu.Lock()
	if fw.closed {
		fw.mu.Unlock()
		return
	}
	if t := fw.timers[filePath]; t != nil {
		t.Stop()
	}
	if rt := fw.removeTimers[filePath]; rt != nil {
		rt.Stop()
		delete(fw.removeTimers, filePath)
	}
	fw.timers[filePath] = time.AfterFunc(fw.settle, func() {
		fw.mu.Lock()
		if fw.closed {
			fw.mu.Unlock()
			return
		}
		delete(fw.timers, filePath)
		fn := fw.onReady
		fw.mu.Unlock()
		cur, err := os.Lstat(filePath)
		if err != nil || cur.IsDir() || cur.Mode()&os.ModeSymlink != 0 {
			return
		}
		if cur.Size() != prevSize || !cur.ModTime().Equal(prevMod) {
			fw.scheduleSettle(folder, filePath)
			return
		}
		if fn != nil {
			fw.cbWg.Add(1)
			defer fw.cbWg.Done()
			fw.mu.Lock()
			fw.inFlightCallbacks++
			fw.mu.Unlock()
			defer func() {
				fw.mu.Lock()
				fw.inFlightCallbacks--
				fw.mu.Unlock()
			}()
			fn(folder, filePath)
		}
	})
	fw.mu.Unlock()
}

// WaitSettleIdle blocks until all pending debounce settle timers and their callbacks finish.
func (fw *FolderWatcher) WaitSettleIdle(ctx context.Context) {
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		fw.mu.Lock()
		pending := len(fw.timers) + fw.inFlightCallbacks
		closed := fw.closed
		fw.mu.Unlock()
		if closed || pending == 0 {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (fw *FolderWatcher) scheduleRemove(folder SyncFolder, removedPath string) {
	fw.mu.Lock()
	if fw.closed {
		fw.mu.Unlock()
		return
	}
	if wt := fw.timers[removedPath]; wt != nil {
		wt.Stop()
		delete(fw.timers, removedPath)
	}
	if rt := fw.removeTimers[removedPath]; rt != nil {
		rt.Stop()
	}
	delay := fw.removeDebounce
	if delay <= 0 {
		delay = DefaultRemoveDebounce
	}
	fw.removeTimers[removedPath] = time.AfterFunc(delay, func() {
		fw.mu.Lock()
		if fw.closed {
			fw.mu.Unlock()
			return
		}
		delete(fw.removeTimers, removedPath)
		fn := fw.onRemove
		fw.mu.Unlock()
		if fn == nil {
			return
		}
		if _, err := os.Stat(removedPath); os.IsNotExist(err) {
			fw.cbWg.Add(1)
			defer fw.cbWg.Done()
			fn(folder, removedPath)
		}
	})
	fw.mu.Unlock()
}

func (fw *FolderWatcher) watchTree(root string) error {
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		rel, rErr := filepath.Rel(root, p)
		if rErr == nil && rel != "." && ShouldIgnorePath(rel) {
			return filepath.SkipDir
		}
		return fw.watcher.Add(p)
	})
}

func (fw *FolderWatcher) matchFolder(filePath string) (SyncFolder, bool) {
	fw.mu.Lock()
	defer fw.mu.Unlock()
	realPath, _ := filepath.EvalSymlinks(filePath)
	for _, f := range fw.folders {
		if strings.HasPrefix(filePath, f.LocalPath+string(filepath.Separator)) || filePath == f.LocalPath {
			return f, true
		}
		if realPath != "" && (strings.HasPrefix(realPath, f.LocalPath+string(filepath.Separator)) || realPath == f.LocalPath) {
			return f, true
		}
	}
	return SyncFolder{}, false
}
