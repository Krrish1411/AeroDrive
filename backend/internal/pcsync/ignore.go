package pcsync

import (
	"path/filepath"
	"strings"
)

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
