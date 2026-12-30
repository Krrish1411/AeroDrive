//go:build linux && !android && (amd64 || arm64)

package mount

import (
	"bytes"
	"context"
	"encoding/hex"
	"io"
	"mime"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"
	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/engine"
	"github.com/zeebo/blake3"
)

const fuseRAMWriteCap = 8 * 1024 * 1024

type fuseWriteHandle struct {
	mu       sync.Mutex
	mgr      *Manager
	drive    string
	parentID string
	nodeID   string
	name     string
	fileNode *fuseFileNode
	ramBuf   []byte
	tmpFile  *os.File
	tmpPath  string
	dirty    bool
	flushed  bool
}

var _ = (fs.FileReader)((*fuseWriteHandle)(nil))
var _ = (fs.FileWriter)((*fuseWriteHandle)(nil))
var _ = (fs.FileFlusher)((*fuseWriteHandle)(nil))
var _ = (fs.FileFsyncer)((*fuseWriteHandle)(nil))
var _ = (fs.FileReleaser)((*fuseWriteHandle)(nil))

func (h *fuseWriteHandle) Fsync(ctx context.Context, _ uint32) syscall.Errno {
	return h.Flush(ctx)
}

func (h *fuseWriteHandle) Read(_ context.Context, dest []byte, off int64) (fuse.ReadResult, syscall.Errno) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.drive == "vault" && (h.mgr == nil || !h.mgr.isVaultUnlocked()) {
		return nil, syscall.EACCES
	}
	if len(dest) == 0 || off < 0 {
		return fuse.ReadResultData(nil), 0
	}
	if h.tmpFile != nil {
		n, err := h.tmpFile.ReadAt(dest, off)
		if err != nil && err != io.EOF {
			return nil, syscall.EIO
		}
		return fuse.ReadResultData(dest[:n]), 0
	}
	if off >= int64(len(h.ramBuf)) {
		return fuse.ReadResultData(nil), 0
	}
	n := copy(dest, h.ramBuf[off:])
	return fuse.ReadResultData(dest[:n]), 0
}

func (h *fuseWriteHandle) Write(_ context.Context, data []byte, off int64) (uint32, syscall.Errno) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.drive == "vault" && !h.mgr.isVaultUnlocked() {
		return 0, syscall.EACCES
	}
	end := off + int64(len(data))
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
	if h.drive == "vault" && !h.mgr.isVaultUnlocked() {
		return syscall.EACCES
	}
	if h.tmpFile != nil {
		if err := h.tmpFile.Truncate(sz); err != nil {
			return syscall.EIO
		}
		h.dirty = true
		h.flushed = false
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
		h.tmpFile = tf
		h.tmpPath = tf.Name()
	}
	h.dirty = true
	h.flushed = false
	return 0
}

func (h *fuseWriteHandle) Flush(ctx context.Context) syscall.Errno {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.dirty || h.flushed {
		return 0
	}
	return h.commitLocked(ctx)
}

func (h *fuseWriteHandle) Release(ctx context.Context) syscall.Errno {
	h.mu.Lock()
	defer h.mu.Unlock()
	var errno syscall.Errno
	if h.dirty && !h.flushed {
		errno = h.commitLocked(ctx)
	}
	if len(h.ramBuf) > 0 {
		clear(h.ramBuf)
		h.ramBuf = nil
	}
	if h.tmpFile != nil {
		_ = h.tmpFile.Close()
		h.tmpFile = nil
	}
	if h.tmpPath != "" {
		_ = os.Remove(h.tmpPath)
		h.tmpPath = ""
	}
	return errno
}

func (h *fuseWriteHandle) commitLocked(ctx context.Context) syscall.Errno {
	hooks := h.mgr.getWriteHooks()
	if hooks.CommitVolume == nil {
		return syscall.ENODEV
	}
	db := h.mgr.driveDB(h.drive)
	if db == nil {
		return syscall.EACCES
	}
	var src io.Reader
	var size int64
	if h.tmpFile != nil {
		st, err := h.tmpFile.Stat()
		if err != nil {
			return syscall.EIO
		}
		size = st.Size()
		if _, err := h.tmpFile.Seek(0, io.SeekStart); err != nil {
			return syscall.EIO
		}
		src = h.tmpFile
	} else {
		size = int64(len(h.ramBuf))
		src = bytes.NewReader(h.ramBuf)
	}
	mimeType := mime.TypeByExtension(strings.ToLower(filepath.Ext(h.name)))
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	cat := inferMountCategory(h.name, mimeType)
	hasher := blake3.New()
	tee := io.TeeReader(src, hasher)
	if h.drive != "vault" {
		if _, err := io.Copy(io.Discard, tee); err != nil {
			return syscall.EIO
		}
		hashHex := hex.EncodeToString(hasher.Sum(nil))
		if _, hit, dErr := engine.CheckAndLinkIndividualDedup(ctx, db, h.parentID, h.name, mimeType, cat, hashHex); dErr == nil && hit {
			h.flushed = true
			h.mgr.notifyChanged(ctx, h.drive)
			return 0
		}
		if h.tmpFile != nil {
			_, _ = h.tmpFile.Seek(0, io.SeekStart)
			src = h.tmpFile
		} else {
			src = bytes.NewReader(h.ramBuf)
		}
	}
	kind := "individual"
	isEnc := 0
	var uploadSrc io.Reader = src
	if h.drive == "vault" {
		mk, err := h.mgr.vaultHolder.CopyKey()
		if err != nil {
			return syscall.EACCES
		}
		defer clear(mk)
		kind = "vault_volume"
		isEnc = 1
		encR, err := crypto.NewADVCEncryptReader(src, mk)
		if err != nil {
			return syscall.EIO
		}
		uploadSrc = encR
	}
	uploadSrc, finishTransfer := wrapFuseProgressReader(uploadSrc, h.drive, h.name, size, hooks.ReportTransfer)
	blobID, chID, topicID, msgID, err := hooks.CommitVolume(ctx, kind, uploadSrc)
	finishTransfer(err)
	if err != nil {
		return syscall.EIO
	}
	now := time.Now().Unix()
	var hashVal any = hex.EncodeToString(hasher.Sum(nil))
	if h.drive == "vault" {
		hashVal = nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return syscall.EIO
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, blake3_hash, ref_count, dead_bytes, is_encrypted, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, 1, 0, ?, ?)`, blobID, kind, chID, topicID, msgID, size, hashVal, isEnc, now); err != nil {
		return syscall.EIO
	}
	if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at) VALUES (?, ?, ?, 'file', ?, ?, ?, ?, 0, ?, ?)`, h.nodeID, h.parentID, h.name, mimeType, cat, size, blobID, now, now); err != nil {
		return syscall.EIO
	}
	if err := tx.Commit(); err != nil {
		return syscall.EIO
	}
	if h.fileNode != nil {
		h.fileNode.setSizeAndTime(uint64(size), uint64(now))
	}
	if h.mgr.cache != nil {
		h.mgr.cache.InvalidatePrefix(h.drive + ":" + h.nodeID + ":")
	}
	h.flushed = true
	h.mgr.notifyChanged(ctx, h.drive)
	return 0
}
