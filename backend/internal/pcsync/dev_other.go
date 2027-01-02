//go:build windows

package pcsync

import "io/fs"

func fileDeviceID(_ fs.FileInfo) (uint64, bool) {
	return 0, false
}
