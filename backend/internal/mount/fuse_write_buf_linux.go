//go:build linux && !android && (amd64 || arm64)

package mount

import (
	"context"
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

func (h *fuseWriteHandle) writeBytesLocked(data []byte, off int64) (uint32, syscall.Errno) {
	end := off + int64(len(data))
	if end > h.maxWriteBytes() {
		return 0, syscall.EFBIG
	}
	if h.tmpFile == nil && end <= fuseRAMWriteCap {
		if int64(len(h.ramBuf)) < end {
			grown := make([]byte, end)
			copy(grown, h.ramBuf)
			clear(h.ramBuf)
			h.ramBuf = grown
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
		tf, err := os.CreateTemp("", "aerodrive-fuse-*")
		if err != nil {
			return 0, syscall.EIO
		}
		_ = os.Chmod(tf.Name(), 0o600)
		if len(h.ramBuf) > 0 {
			_, _ = tf.Write(h.ramBuf)
			clear(h.ramBuf)
			h.ramBuf = nil
		}
		h.tmpFile = tf
		h.tmpPath = tf.Name()
	}
	if _, err := h.tmpFile.WriteAt(data, off); err != nil {
		return 0, syscall.EIO
	}
	h.dirty = true
	h.flushed = false
	return uint32(len(data)), 0
}

func (h *fuseWriteHandle) truncateTo(sz int64) syscall.Errno {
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
		if errno := h.hydrateLocked(context.Background()); errno != 0 {
			return errno
		}
	}
	if h.tmpFile != nil {
		if err := h.tmpFile.Truncate(sz); err != nil {
			return syscall.EIO
		}
		h.dirty, h.flushed = true, false
		return 0
	}
	if sz <= int64(len(h.ramBuf)) {
		clear(h.ramBuf[sz:])
		h.ramBuf = h.ramBuf[:sz]
	} else if sz <= fuseRAMWriteCap {
		grown := make([]byte, sz)
		copy(grown, h.ramBuf)
		clear(h.ramBuf)
		h.ramBuf = grown
	} else {
		if h.drive == "vault" {
			return syscall.EFBIG
		}
		tf, err := os.CreateTemp("", "aerodrive-fuse-*")
		if err != nil {
			return syscall.EIO
		}
		_ = os.Chmod(tf.Name(), 0o600)
		if len(h.ramBuf) > 0 {
			_, _ = tf.Write(h.ramBuf)
			clear(h.ramBuf)
			h.ramBuf = nil
		}
		if err := tf.Truncate(sz); err != nil {
			_ = tf.Close()
			_ = os.Remove(tf.Name())
			return syscall.EIO
		}
		h.tmpFile, h.tmpPath = tf, tf.Name()
	}
	h.dirty, h.flushed = true, false
	return 0
}
