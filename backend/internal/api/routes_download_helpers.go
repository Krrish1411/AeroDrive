package api

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

func sanitizeDownloadFilename(raw string) string {
	base := filepath.Base(strings.TrimSpace(raw))
	var b strings.Builder
	b.Grow(len(base))
	for _, r := range base {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(`<>:"/\|?*`, r) {
			continue
		}
		b.WriteRune(r)
	}
	clean := strings.TrimRight(strings.TrimSpace(b.String()), ". ")
	if clean == "" || clean == "." || clean == ".." {
		return "aerodrive-download"
	}
	return clean
}

func verifyDestContainmentNoSymlink(destRoot, relPath string) (string, error) {
	absRoot, err := filepath.Abs(destRoot)
	if err != nil {
		return "", err
	}
	rawDest := filepath.Join(absRoot, relPath)
	absDest, err := filepath.Abs(rawDest)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(absRoot, absDest)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("download path escapes destination root")
	}
	cur := absRoot
	parentRel := filepath.Dir(rel)
	if parentRel != "." && parentRel != "" {
		for _, seg := range strings.Split(parentRel, string(filepath.Separator)) {
			if seg == "" || seg == "." {
				continue
			}
			cur = filepath.Join(cur, seg)
			info, lErr := os.Lstat(cur)
			if lErr != nil {
				if os.IsNotExist(lErr) {
					continue
				}
				return "", lErr
			}
			if info.Mode()&os.ModeSymlink != 0 {
				return "", fmt.Errorf("refusing to traverse symlink directory %s", seg)
			}
		}
	}
	return absDest, nil
}

var downloadReserveMu sync.Mutex

func reserveDownloadPath(dir, name string) (finalPath, tmpPath string, f *os.File, err error) {
	downloadReserveMu.Lock()
	defer downloadReserveMu.Unlock()

	tryReserve := func(candidate string) (string, string, *os.File, bool) {
		if _, err := os.Stat(candidate); !os.IsNotExist(err) {
			return "", "", nil, false
		}
		tp := candidate + ".part"
		if _, err := os.Stat(tp); !os.IsNotExist(err) {
			return "", "", nil, false
		}
		hf, oErr := os.OpenFile(tp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if oErr != nil {
			return "", "", nil, false
		}
		return candidate, tp, hf, true
	}

	if fp, tp, hf, ok := tryReserve(filepath.Join(dir, name)); ok {
		return fp, tp, hf, nil
	}
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 1; i < 1000; i++ {
		if fp, tp, hf, ok := tryReserve(filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, i, ext))); ok {
			return fp, tp, hf, nil
		}
	}
	tsCand := filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, time.Now().UnixMilli(), ext))
	tp := tsCand + ".part"
	hf, oErr := os.OpenFile(tp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if oErr != nil {
		return "", "", nil, oErr
	}
	return tsCand, tp, hf, nil
}
