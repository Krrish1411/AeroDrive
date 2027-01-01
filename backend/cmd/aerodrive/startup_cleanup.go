package main

import (
	"os"
	"path/filepath"
	"strings"
)

// sweepOrphanTempFiles removes leftover FUSE and PC Sync repack temp files from prior crashes.
func sweepOrphanTempFiles() {
	tmpDir := os.TempDir()
	entries, err := os.ReadDir(tmpDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, "aerodrive-fuse-") || strings.HasPrefix(name, "aerodrive-pcsync-repack-") || strings.HasPrefix(name, "aerodrive-thumb-") {
			_ = os.RemoveAll(filepath.Join(tmpDir, name))
		}
	}
}
