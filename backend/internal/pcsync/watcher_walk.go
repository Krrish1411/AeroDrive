package pcsync

import (
	"io/fs"
	"os"
	"path/filepath"
)

func (fw *FolderWatcher) walkAndEnqueueDir(f SyncFolder, dirPath string) {
	rootInfo, rootErr := os.Lstat(f.LocalPath)
	rootDev, hasRootDev := uint64(0), false
	if rootErr == nil {
		rootDev, hasRootDev = fileDeviceID(rootInfo)
	}
	_ = filepath.WalkDir(dirPath, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		if rel, rErr := filepath.Rel(f.LocalPath, p); rErr == nil && ShouldIgnorePath(rel) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if hasRootDev {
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
		if !d.Type().IsRegular() {
			return nil
		}
		fw.scheduleSettle(f, p)
		return nil
	})
}
