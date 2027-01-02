package pcsync

import (
	"context"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func (fw *FolderWatcher) scheduleSettle(folder SyncFolder, filePath string) {
	info, err := os.Lstat(filePath)
	if err != nil || !info.Mode().IsRegular() {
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
		fw.cbWg.Add(1)
		fw.inFlightCallbacks++
		fw.mu.Unlock()
		defer func() {
			fw.mu.Lock()
			fw.inFlightCallbacks--
			fw.mu.Unlock()
			fw.cbWg.Done()
		}()
		cur, err := os.Lstat(filePath)
		if err != nil || !cur.Mode().IsRegular() {
			return
		}
		if cur.Size() != prevSize || !cur.ModTime().Equal(prevMod) {
			fw.scheduleSettle(folder, filePath)
			return
		}
		if fn != nil {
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
		fw.cbWg.Add(1)
		fw.inFlightCallbacks++
		fw.mu.Unlock()
		defer func() {
			fw.mu.Lock()
			fw.inFlightCallbacks--
			fw.mu.Unlock()
			fw.cbWg.Done()
		}()
		if fn == nil {
			return
		}
		if _, err := os.Lstat(removedPath); os.IsNotExist(err) {
			fn(folder, removedPath)
		}
	})
	fw.mu.Unlock()
}

func (fw *FolderWatcher) watchTree(root string) error {
	rootInfo, rootErr := os.Lstat(root)
	if rootErr != nil || !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
		if rootErr != nil {
			log.Printf("pcsync: watchTree root stat error at %s: %v", root, rootErr)
		}
		return rootErr
	}
	rootDev, hasRootDev := fileDeviceID(rootInfo)
	var firstErr error
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			log.Printf("pcsync: watchTree walk error at %s: %v", p, err)
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		if !d.IsDir() {
			return nil
		}
		if p != root {
			rel, rErr := filepath.Rel(root, p)
			if rErr == nil && rel != "." && ShouldIgnorePath(rel) {
				return filepath.SkipDir
			}
			if hasRootDev {
				if info, iErr := d.Info(); iErr == nil {
					if dev, ok := fileDeviceID(info); ok && dev != rootDev {
						return filepath.SkipDir
					}
				}
			}
		}
		if addErr := fw.watcher.Add(p); addErr != nil {
			if errors.Is(addErr, syscall.ENOSPC) {
				log.Printf("pcsync: inotify watch limit reached (ENOSPC) at %s: %v", p, addErr)
			} else {
				log.Printf("pcsync: watchTree add error at %s: %v", p, addErr)
			}
			if firstErr == nil {
				firstErr = addErr
			}
		}
		return nil
	})
	return firstErr
}

func (fw *FolderWatcher) matchFolder(filePath string) (SyncFolder, bool) {
	realPath, _ := filepath.EvalSymlinks(filePath)
	sep := string(filepath.Separator)
	fw.mu.Lock()
	defer fw.mu.Unlock()
	for _, f := range fw.folders {
		if strings.HasPrefix(filePath, f.LocalPath+sep) || filePath == f.LocalPath {
			return f, true
		}
		fReal, _ := filepath.EvalSymlinks(f.LocalPath)
		if realPath != "" && (strings.HasPrefix(realPath, f.LocalPath+sep) || realPath == f.LocalPath) {
			return f, true
		}
		if realPath != "" && fReal != "" && (strings.HasPrefix(realPath, fReal+sep) || realPath == fReal) {
			return f, true
		}
	}
	return SyncFolder{}, false
}
