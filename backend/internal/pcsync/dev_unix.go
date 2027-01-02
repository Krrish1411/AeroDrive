//go:build !windows

package pcsync

import (
	"io/fs"
	"syscall"
)

func fileDeviceID(info fs.FileInfo) (uint64, bool) {
	if info == nil {
		return 0, false
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok && st != nil {
		return uint64(st.Dev), true
	}
	return 0, false
}
