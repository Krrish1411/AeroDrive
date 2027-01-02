package api

import (
	"path/filepath"
	"strings"
)

func isPathInsideDataDir(dataDir, target string) bool {
	if strings.TrimSpace(dataDir) == "" || strings.TrimSpace(target) == "" {
		return false
	}
	dataAbs, err := filepath.Abs(dataDir)
	if err != nil {
		return false
	}
	if eval, eErr := filepath.EvalSymlinks(dataAbs); eErr == nil {
		dataAbs = eval
	}
	targetAbs, err := filepath.Abs(target)
	if err != nil {
		return true
	}
	if eval, eErr := filepath.EvalSymlinks(targetAbs); eErr == nil {
		targetAbs = eval
	}
	dataClean := filepath.Clean(dataAbs)
	targetClean := filepath.Clean(targetAbs)
	if targetClean == dataClean {
		return true
	}
	sep := string(filepath.Separator)
	return strings.HasPrefix(targetClean, dataClean+sep)
}

func hasFailedDirPrefix(failedDirs map[string]bool, fp string) bool {
	if len(failedDirs) == 0 {
		return false
	}
	sep := string(filepath.Separator)
	for cur := filepath.Dir(fp); ; {
		if failedDirs[cur] {
			return true
		}
		parent := filepath.Dir(cur)
		if parent == cur || !strings.Contains(cur, sep) {
			break
		}
		cur = parent
	}
	return false
}
