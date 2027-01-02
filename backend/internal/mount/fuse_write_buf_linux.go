//go:build linux && !android && (amd64 || arm64)

package mount

import (
	"context"
	"errors"
	"os"
	"syscall"
)

func (h *fuseWriteHandle) maxWriteBytes() int64 {
	maxBytes := int64(fuseRAMWriteCap)
	if h.drive != "vault" && h.mgr != nil && h.mgr.adapter != nil {
		if capMB := h.mgr.adapter.CapMB(); capMB > 0 {
			maxBytes = int64(capMB) * 1024 * 1024
		}
	}
	return maxBytes
}

func (h *fuseWriteHandle) currentSizeLocked() int64 {
	if h.tmpFile != nil {
		if st, err := h.tmpFile.Stat(); err == nil {
			return st.Size()
		}
	}
	return int64(len(h.ramBuf))
}

func (h *fuseWriteHandle) spillRAMToTempLocked() syscall.Errno {
	tf, err := os.CreateTemp("", "aerodrive-fuse-*")
	if err != nil {
		return syscall.EIO
	}
	_ = os.Chmod(tf.Name(), 0o600)
	if len(h.ramBuf) > 0 {
		n, wErr := tf.Write(h.ramBuf)
		if wErr != nil || n != len(h.ramBuf) {
			name := tf.Name()
			_ = tf.Close()
			_ = os.Remove(name)
			if wErr != nil && errorsIsNoSpace(wErr) {
				return syscall.ENOSPC
			}
			return syscall.EIO
		}
		clear(h.ramBuf)
		h.ramBuf = nil
	}
	h.tmpFile = tf
	h.tmpPath = tf.Name()
	return 0
}

func errorsIsNoSpace(err error) bool {
	return err != nil && (errors.Is(err, syscall.ENOSPC) || containsNoSpace(err.Error()))
}

func containsNoSpace(s string) bool {
	for i := 0; i+13 <= len(s); i++ {
		if s[i:i+13] == "no space left" {
			return true
		}
	}
	return false
}

func (h *fuseWriteHandle) writeBytesLocked(data []byte, off int64) (uint32, syscall.Errno) {
	if off < 0 {
		return 0, syscall.EINVAL
	}
	maxBytes := h.maxWriteBytes()
	dataLen := int64(len(data))
	if off > maxBytes || dataLen > maxBytes-off {
		return 0, syscall.EFBIG
	}
	end := off + dataLen
	if h.tmpFile == nil && end <= fuseRAMWriteCap {
		if int64(len(h.ramBuf)) < end {
			if int64(cap(h.ramBuf)) < end {
				newCap := int64(cap(h.ramBuf)) * 2
				if newCap < 4096 {
					newCap = 4096
				}
				if newCap < end {
					newCap = end
				}
				if newCap > fuseRAMWriteCap {
					newCap = fuseRAMWriteCap
				}
				grown := make([]byte, end, newCap)
				copy(grown, h.ramBuf)
				clear(h.ramBuf[:cap(h.ramBuf)])
				h.ramBuf = grown
			} else {
				h.ramBuf = h.ramBuf[:end]
			}
		}
		copy(h.ramBuf[off:], data)
		h.dirty = true
		h.flushed = false
		return uint32(len(data)), 0
	}
	if h.drive == "vault" {
		return 0, syscall.EFBIG
	}
	if h.tmpFile == nil {
		if errno := h.spillRAMToTempLocked(); errno != 0 {
			return 0, errno
		}
	}
	if _, err := h.tmpFile.WriteAt(data, off); err != nil {
		if errorsIsNoSpace(err) {
			return 0, syscall.ENOSPC
		}
		return 0, syscall.EIO
	}
	h.dirty = true
	h.flushed = false
	return uint32(len(data)), 0
}

func (h *fuseWriteHandle) truncateTo(ctx context.Context, sz int64) syscall.Errno {
	if sz < 0 {
		return syscall.EINVAL
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.waitCommitLocked()
	if h.invalidated || (h.drive == "vault" && !h.mgr.isVaultUnlocked()) {
		return syscall.EACCES
	}
	if sz > h.maxWriteBytes() {
		return syscall.EFBIG
	}
	if sz == 0 {
		h.needsHydrate = false
	} else if h.needsHydrate {
		if errno := h.hydrateLocked(ctx); errno != 0 {
			return errno
		}
	}
	if h.tmpFile != nil {
		if err := h.tmpFile.Truncate(sz); err != nil {
			if errorsIsNoSpace(err) {
				return syscall.ENOSPC
			}
			return syscall.EIO
		}
		h.dirty, h.flushed = true, false
		return 0
	}
	if sz <= int64(len(h.ramBuf)) {
		clear(h.ramBuf[sz:])
		h.ramBuf = h.ramBuf[:sz]
	} else if sz <= fuseRAMWriteCap {
		if int64(cap(h.ramBuf)) >= sz {
			h.ramBuf = h.ramBuf[:sz]
		} else {
			grown := make([]byte, sz)
			copy(grown, h.ramBuf)
			clear(h.ramBuf[:cap(h.ramBuf)])
			h.ramBuf = grown
		}
	} else {
		if h.drive == "vault" {
			return syscall.EFBIG
		}
		if errno := h.spillRAMToTempLocked(); errno != 0 {
			return errno
		}
		if err := h.tmpFile.Truncate(sz); err != nil {
			if errorsIsNoSpace(err) {
				return syscall.ENOSPC
			}
			return syscall.EIO
		}
	}
	h.dirty, h.flushed = true, false
	return 0
}
