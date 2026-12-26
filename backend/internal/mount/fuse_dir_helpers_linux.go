//go:build linux && !android && (amd64 || arm64)

package mount

import (
	"fmt"
	"path/filepath"
	"strings"
)

func sanitizeFuseEntryName(name string) string {
	s := strings.ReplaceAll(strings.TrimSpace(name), "\\", "/")
	if idx := strings.LastIndex(s, "/"); idx >= 0 {
		s = s[idx+1:]
	}
	if s == "" || s == "." || s == ".." {
		return "unnamed"
	}
	return s
}

func dedupeFuseEntryName(clean string, seen map[string]int) string {
	key := strings.ToLower(clean)
	count, exists := seen[key]
	if !exists {
		seen[key] = 1
		return clean
	}
	seen[key] = count + 1
	ext := filepath.Ext(clean)
	base := strings.TrimSuffix(clean, ext)
	return fmt.Sprintf("%s (%d)%s", base, count+1, ext)
}
