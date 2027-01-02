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
	ext := filepath.Ext(clean)
	base := strings.TrimSuffix(clean, ext)
	for k := count + 1; ; k++ {
		cand := fmt.Sprintf("%s (%d)%s", base, k, ext)
		ck := strings.ToLower(cand)
		if seen[ck] == 0 {
			seen[key] = k
			seen[ck] = 1
			return cand
		}
	}
}
