package api

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

const maxDownloadFilenameBytes = 220

func truncateDownloadUTF8Name(name string, maxBytes int) string {
	if maxBytes <= 0 || len(name) <= maxBytes {
		return name
	}
	ext := filepath.Ext(name)
	base := name
	if ext != "" && ext != name && len(ext) < maxBytes-4 {
		base = strings.TrimSuffix(name, ext)
	} else {
		ext = ""
	}
	budget := maxBytes - len(ext)
	var b strings.Builder
	b.Grow(budget + len(ext))
	for _, r := range base {
		rl := utf8.RuneLen(r)
		if b.Len()+rl > budget {
			break
		}
		b.WriteRune(r)
	}
	res := strings.TrimSpace(b.String())
	if res == "" {
		res = "file"
	}
	return res + ext
}

func truncateDownloadWithSuffix(base, ext, suffix string, maxBytes int) string {
	if len(ext)+len(suffix) >= maxBytes-1 {
		ext = ""
	}
	budget := maxBytes - len(ext) - len(suffix)
	if budget < 1 {
		return truncateDownloadUTF8Name(base+suffix, maxBytes)
	}
	return truncateDownloadUTF8Name(base, budget) + suffix + ext
}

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
	if vfs.IsWindowsReservedName(clean) {
		clean = "_" + clean
	}
	return truncateDownloadUTF8Name(clean, maxDownloadFilenameBytes)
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

	name = truncateDownloadUTF8Name(name, maxDownloadFilenameBytes)
	if fp, tp, hf, ok := tryReserve(filepath.Join(dir, name)); ok {
		return fp, tp, hf, nil
	}
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 1; i < 1000; i++ {
		cand := truncateDownloadWithSuffix(base, ext, fmt.Sprintf(" (%d)", i), maxDownloadFilenameBytes)
		if fp, tp, hf, ok := tryReserve(filepath.Join(dir, cand)); ok {
			return fp, tp, hf, nil
		}
	}
	tsSuffix := fmt.Sprintf(" (%d)", time.Now().UnixMilli())
	tsCand := filepath.Join(dir, truncateDownloadWithSuffix(base, ext, tsSuffix, maxDownloadFilenameBytes))
	tp := tsCand + ".part"
	hf, oErr := os.OpenFile(tp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if oErr != nil {
		return "", "", nil, oErr
	}
	return tsCand, tp, hf, nil
}
