//go:build linux && !android && (amd64 || arm64)

package mount

import (
	"context"
	"fmt"
	"log"
	"sync"
	"syscall"

	"github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"
	"github.com/krrish1411/aerodrive/backend/internal/engine"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

type fuseFileNode struct {
	fs.Inode
	mu     sync.RWMutex
	mgr    *Manager
	drive  string
	nodeID string
	size   uint64
	mtime  uint64
}

func (f *fuseFileNode) setSizeAndTime(size, mtime uint64) {
	f.mu.Lock()
	f.size = size
	if mtime > 0 {
		f.mtime = mtime
	}
	f.mu.Unlock()
}

var _ = (fs.NodeGetattrer)((*fuseFileNode)(nil))
var _ = (fs.NodeOpener)((*fuseFileNode)(nil))
var _ = (fs.NodeReader)((*fuseFileNode)(nil))
var _ = (fs.NodeFsyncer)((*fuseFileNode)(nil))

func (f *fuseFileNode) Fsync(ctx context.Context, fh fs.FileHandle, flags uint32) syscall.Errno {
	if wh, ok := fh.(*fuseWriteHandle); ok && wh != nil {
		return wh.Fsync(ctx, flags)
	}
	return 0
}

func (f *fuseFileNode) Getattr(_ context.Context, _ fs.FileHandle, out *fuse.AttrOut) syscall.Errno {
	f.mu.RLock()
	sz, mt := f.size, f.mtime
	f.mu.RUnlock()
	applyFileAttrWithTime(&out.Attr, sz, mt)
	return 0
}

func (f *fuseFileNode) Open(ctx context.Context, flags uint32) (fs.FileHandle, uint32, syscall.Errno) {
	if f.drive == "vault" && (f.mgr == nil || !f.mgr.isVaultUnlocked()) {
		return nil, 0, syscall.EACCES
	}
	isWrite := flags&(syscall.O_WRONLY|syscall.O_RDWR|syscall.O_APPEND|syscall.O_TRUNC) != 0
	if isWrite && f.mgr != nil {
		db := f.mgr.driveDB(f.drive)
		if db == nil {
			return nil, 0, syscall.EACCES
		}
		var parentID, name string
		var existingSize int64
		if err := db.QueryRowContext(ctx, `SELECT parent_id, name, size_bytes FROM nodes WHERE id = ? AND is_trashed = 0`, f.nodeID).Scan(&parentID, &name, &existingSize); err != nil {
			return nil, 0, syscall.ENOENT
		}
		if flags&syscall.O_TRUNC == 0 {
			if f.drive == "vault" && existingSize > fuseRAMWriteCap {
				return nil, 0, syscall.EFBIG
			}
			if f.mgr.adapter != nil {
				if err := f.mgr.adapter.CheckInPlaceEdit(vfs.Node{Name: name, SizeBytes: existingSize}); err != nil {
					return nil, 0, syscall.EFBIG
				}
			}
		}
		wfh := &fuseWriteHandle{
			mgr:      f.mgr,
			drive:    f.drive,
			parentID: parentID,
			nodeID:   f.nodeID,
			name:     name,
			fileNode: f,
		}
		if flags&syscall.O_TRUNC == 0 && existingSize > 0 {
			node, nErr := vfs.GetNode(ctx, db, f.nodeID)
			if nErr != nil {
				return nil, 0, syscall.ENOENT
			}
			var masterKey []byte
			if f.drive == "vault" {
				mk, err := f.mgr.vaultHolder.CopyKey()
				if err != nil {
					return nil, 0, syscall.EACCES
				}
				masterKey = mk
				defer clear(masterKey)
			}
			fetcher := f.mgr.getBlobFetcher()
			if fetcher == nil {
				return nil, 0, syscall.ENODEV
			}
			for off := int64(0); off < existingSize; {
				length := int64(engine.ChunkSize)
				if existingSize-off < length {
					length = existingSize - off
				}
				chunk, rErr := engine.ReadNodeRangeDB(ctx, db, node, fetcher, masterKey, off, length)
				if rErr != nil {
					_ = wfh.Release(ctx)
					log.Printf("aerodrive.fuse: open %s/%s failed: %v", f.drive, f.nodeID, rErr)
					return nil, 0, syscall.EIO
				}
				if _, wErr := wfh.Write(ctx, chunk, off); wErr != 0 {
					clear(chunk)
					_ = wfh.Release(ctx)
					return nil, 0, wErr
				}
				n := int64(len(chunk))
				clear(chunk)
				if n == 0 {
					break
				}
				off += n
			}
			wfh.dirty = false
			wfh.flushed = true
		} else if flags&syscall.O_TRUNC != 0 {
			wfh.dirty = true
			wfh.flushed = false
		}
		return wfh, fuse.FOPEN_DIRECT_IO, 0
	}
	if f.drive == "vault" {
		// Prevent Linux kernel page cache from retaining decrypted Vault plaintext after lock.
		return nil, fuse.FOPEN_DIRECT_IO, 0
	}
	return nil, fuse.FOPEN_KEEP_CACHE, 0
}

func (f *fuseFileNode) Read(ctx context.Context, _ fs.FileHandle, dest []byte, off int64) (fuse.ReadResult, syscall.Errno) {
	f.mu.RLock()
	sz := f.size
	f.mu.RUnlock()
	if off >= int64(sz) || len(dest) == 0 {
		return fuse.ReadResultData(nil), 0
	}
	if f.mgr == nil {
		return nil, syscall.EIO
	}

	var masterKey []byte
	if f.drive == "vault" {
		if !f.mgr.isVaultUnlocked() {
			return nil, syscall.EACCES
		}
		mk, err := f.mgr.vaultHolder.CopyKey()
		if err != nil {
			return nil, syscall.EACCES
		}
		masterKey = mk
		defer clear(masterKey)
	}

	db := f.mgr.driveDB(f.drive)
	if db == nil {
		return nil, syscall.EACCES
	}
	node, err := vfs.GetNode(ctx, db, f.nodeID)
	if err != nil {
		return nil, syscall.ENOENT
	}

	cacheKey := fmt.Sprintf("%s:%s:%d:%d", f.drive, f.nodeID, off, len(dest))
	if f.mgr.cache != nil {
		if cached, ok := f.mgr.cache.Get(cacheKey); ok {
			return fuse.ReadResultData(cached), 0
		}
	}

	fetcher := f.mgr.getBlobFetcher()
	if fetcher == nil {
		return nil, syscall.ENODEV
	}
	data, err := engine.ReadNodeRangeDB(ctx, db, node, fetcher, masterKey, off, int64(len(dest)))
	if err != nil {
		log.Printf("aerodrive.fuse: read %s/%s failed: %v", f.drive, f.nodeID, err)
		return nil, syscall.EIO
	}
	if f.mgr.cache != nil {
		f.mgr.cache.Put(cacheKey, data, f.drive == "vault")
	}
	return fuse.ReadResultData(data), 0
}
