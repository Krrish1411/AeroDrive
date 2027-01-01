package pcsync

import (
	"path/filepath"
	"strings"
)

// ShouldIgnorePath returns true for hidden/temp/VCS/partial-download paths.
func ShouldIgnorePath(path string) bool {
	slashed := filepath.ToSlash(path)
	for _, seg := range strings.Split(slashed, "/") {
		if seg == ".git" || seg == "node_modules" || strings.HasPrefix(seg, ".Trash-") {
			return true
		}
	}
	base := filepath.Base(path)
	lower := strings.ToLower(base)
	if lower == ".ds_store" || lower == "thumbs.db" || lower == "desktop.ini" {
		return true
	}
	for _, prefix := range []string{".luciole", ".goutputstream-", ".fuse_hidden", ".~lock.", "._", "~$"} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	if len(base) >= 2 && strings.HasPrefix(base, "#") && strings.HasSuffix(base, "#") {
		return true
	}
	for _, ext := range []string{
		".tmp", ".temp", ".crdownload", ".part", ".partial", ".download",
		".swp", ".swx", ".swo", ".bak", "~", ".luciole",
	} {
		if strings.HasSuffix(lower, ext) {
			return true
		}
	}
	return false
}
