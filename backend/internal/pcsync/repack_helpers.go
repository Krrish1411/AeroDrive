package pcsync

import (
	"fmt"
	"path/filepath"
	"strings"
)

func dedupPCSyncZipName(name string, seen map[string]int) string {
	key := strings.ToLower(name)
	n := seen[key]
	if n == 0 {
		seen[key] = 1
		return name
	}
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for k := n + 1; ; k++ {
		cand := fmt.Sprintf("%s (%d)%s", stem, k, ext)
		if ck := strings.ToLower(cand); seen[ck] == 0 {
			seen[key] = k
			seen[ck] = 1
			return cand
		}
	}
}
