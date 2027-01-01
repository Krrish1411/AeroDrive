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
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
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
	dirty        bool
	flushed      bool
	invalidated  bool
	needsHydrate bool
	existingSize int64
}

var _ = (fs.FileReader)((*fuseWriteHandle)(nil))
var _ = (fs.FileWriter)((*fuseWriteHandle)(nil))
var _ = (fs.FileFlusher)((*fuseWriteHandle)(nil))
var _ = (fs.FileFsyncer)((*fuseWriteHandle)(nil))
var _ = (fs.FileReleaser)((*fuseWriteHandle)(nil))

func (h *fuseWriteHandle) Fsync(ctx context.Context, _ uint32) syscall.Errno {
	return h.Flush(ctx)
}

func (h *fuseWriteHandle) Read(ctx context.Context, dest []byte, off int64) (fuse.ReadResult, syscall.Errno) {
	h.mu.Lock()
	if h.needsHydrate && h.fileNode != nil {
		fn := h.fileNode
		h.mu.Unlock()
		return fn.Read(ctx, nil, dest, off)
	}
	defer h.mu.Unlock()
	if h.invalidated || (h.drive == "vault" && (h.mgr == nil || !h.mgr.isVaultUnlocked())) { return nil, syscall.EACCES }
	if len(dest) == 0 || off < 0 { return fuse.ReadResultData(nil), 0 }
	if h.tmpFile != nil {
		n, err := h.tmpFile.ReadAt(dest, off)
		if err != nil && err != io.EOF { return nil, syscall.EIO }
		return fuse.ReadResultData(dest[:n]), 0
	}
	if off >= int64(len(h.ramBuf)) { return fuse.ReadResultData(nil), 0 }
	return fuse.ReadResultData(dest[:copy(dest, h.ramBuf[off:])]), 0
}

func (h *fuseWriteHandle) hydrateLocked(ctx context.Context) syscall.Errno {
	if !h.needsHydrate { return 0 }
	db := h.mgr.driveDB(h.drive)
	if db == nil { return syscall.EACCES }
	node, err := vfs.GetNode(ctx, db, h.nodeID)
	if err != nil { return syscall.ENOENT }
	var masterKey []byte
	if h.drive == "vault" {
		mk, kErr := h.mgr.vaultHolder.CopyKey()
		if kErr != nil { return syscall.EACCES }
		masterKey = mk
		defer clear(masterKey)
	}
	fetcher := h.mgr.getBlobFetcher()
	if fetcher == nil { return syscall.ENODEV }
	for off := int64(0); off < h.existingSize; {
		ln := min(int64(engine.ChunkSize), h.existingSize-off)
		chunk, rErr := engine.ReadNodeRangeDB(ctx, db, node, fetcher, masterKey, off, ln)
		if rErr != nil { return syscall.EIO }
		if _, wErr := h.writeBytesLocked(chunk, off); wErr != 0 { clear(chunk); return wErr }
		n := int64(len(chunk))
		clear(chunk)
		if n == 0 { break }
		off += n
	}
	h.needsHydrate = false
	h.dirty = false
	h.flushed = true
	return 0
}

func (h *fuseWriteHandle) Write(ctx context.Context, data []byte, off int64) (uint32, syscall.Errno) {
	if off < 0 { return 0, syscall.EINVAL }
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.invalidated || (h.drive == "vault" && !h.mgr.isVaultUnlocked()) { return 0, syscall.EACCES }
	if errno := h.hydrateLocked(ctx); errno != 0 { return 0, errno }
	return h.writeBytesLocked(data, off)
}

func (h *fuseWriteHandle) truncateTo(sz int64) syscall.Errno {
	if sz < 0 { return syscall.EINVAL }
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.invalidated || (h.drive == "vault" && !h.mgr.isVaultUnlocked()) { return syscall.EACCES }
	if sz == 0 {
		h.needsHydrate = false
	} else if h.needsHydrate {
		if errno := h.hydrateLocked(context.Background()); errno != 0 { return errno }
	}
	if h.tmpFile != nil {
		if err := h.tmpFile.Truncate(sz); err != nil { return syscall.EIO }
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
		if h.drive == "vault" { return syscall.EFBIG }
		tf, err := os.CreateTemp("", "aerodrive-fuse-*")
		if err != nil { return syscall.EIO }
		_ = os.Chmod(tf.Name(), 0o600)
		if len(h.ramBuf) > 0 { _, _ = tf.Write(h.ramBuf); clear(h.ramBuf); h.ramBuf = nil }
		if err := tf.Truncate(sz); err != nil { _ = tf.Close(); _ = os.Remove(tf.Name()); return syscall.EIO }
		h.tmpFile, h.tmpPath = tf, tf.Name()
	}
	h.dirty, h.flushed = true, false
	return 0
}

func (h *fuseWriteHandle) Flush(ctx context.Context) syscall.Errno {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.invalidated { return syscall.EACCES }
	if !h.dirty || h.flushed { return 0 }
	return h.commitLocked(ctx)
}

func (h *fuseWriteHandle) Release(ctx context.Context) syscall.Errno {
	defer unregisterVaultHandle(h)
	h.mu.Lock()
	defer h.mu.Unlock()
	var errno syscall.Errno
	if !h.invalidated && h.dirty && !h.flushed { errno = h.commitLocked(ctx) }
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
		if sizeBytes, hit, dErr := commitFuseDedupInPlace(ctx, db, h.nodeID, h.parentID, h.name, mimeType, cat, hashHex); dErr == nil && hit {
			if h.fileNode != nil {
				h.fileNode.setSizeAndTime(uint64(sizeBytes), uint64(time.Now().Unix()))
			}
			if h.mgr.cache != nil {
				h.mgr.cache.InvalidatePrefix(h.drive + ":" + h.nodeID + ":")
			}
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
	if h.invalidated { return syscall.EACCES }
	if h.tmpFile == nil {
		snap := make([]byte, len(h.ramBuf))
		copy(snap, h.ramBuf)
		defer clear(snap)
		src = bytes.NewReader(snap)
	}
	kind, isEnc := "individual", 0
	var uploadSrc io.Reader = src
	if h.drive == "vault" {
		mk, err := h.mgr.vaultHolder.CopyKey()
		if err != nil { return syscall.EACCES }
		defer clear(mk)
		kind, isEnc = "vault_volume", 1
		encR, err := crypto.NewADVCEncryptReader(src, mk)
		if err != nil { return syscall.EIO }
		uploadSrc = encR
	}
	upCtx, tgName := buildFuseUploadContext(ctx, db, h.drive, h.nodeID, h.parentID, h.name, mimeType, size)
	uploadSrc, finishTransfer := wrapFuseProgressReader(uploadSrc, h.drive, tgName, size, hooks.ReportTransfer)
	h.mu.Unlock()
	blobID, chID, topicID, msgID, err := hooks.CommitVolume(upCtx, kind, uploadSrc)
	finishTransfer(err)
	h.mu.Lock()
	if err != nil { return syscall.EIO }
	if h.invalidated {
		if hooks.QueueDelete != nil && chID != 0 && msgID > 0 { hooks.QueueDelete(chID, msgID) }
		return syscall.EACCES
	}
	now := time.Now().Unix()
	var hashVal any = hex.EncodeToString(hasher.Sum(nil))
	if h.drive == "vault" {
		hashVal = nil
	}
	orphans, err := upsertFuseUploadedNode(ctx, db, h.nodeID, h.parentID, h.name, mimeType, cat, blobID, kind, chID, topicID, msgID, size, hashVal, isEnc, now)
	if err != nil {
		if hooks.QueueDelete != nil && chID != 0 && msgID > 0 { hooks.QueueDelete(chID, msgID) }
		return syscall.EIO
	}
	if hooks.QueueDelete != nil {
		for _, o := range orphans { hooks.QueueDelete(o.chID, o.msgID) }
	}
	if h.fileNode != nil {
		h.fileNode.setSizeAndTime(uint64(size), uint64(now))
	}
	if h.mgr.cache != nil {
		h.mgr.cache.InvalidatePrefix(h.drive + ":" + h.nodeID + ":")
	}
	isPdf := mimeType == "application/pdf" || strings.HasSuffix(strings.ToLower(h.name), ".pdf")
	if hooks.EnqueueThumb != nil && (cat == "photo" || strings.HasPrefix(mimeType, "image/") || isPdf) {
		go hooks.EnqueueThumb(h.drive, h.nodeID)
	}
	h.flushed = true
	h.mgr.notifyChanged(ctx, h.drive)
	return 0
}
