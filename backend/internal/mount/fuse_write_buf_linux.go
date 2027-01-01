//go:build linux && !android && (amd64 || arm64)

package mount

import (
	"os"
	"syscall"
)

func (h *fuseWriteHandle) writeBytesLocked(data []byte, off int64) (uint32, syscall.Errno) {
	end := off + int64(len(data))
	maxBytes := int64(fuseRAMWriteCap)
	if h.drive != "vault" && h.mgr != nil && h.mgr.adapter != nil {
		if capMB := h.mgr.adapter.CapMB(); capMB > 0 {
			maxBytes = int64(capMB) * 1024 * 1024
		}
	}
	if end > maxBytes {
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
