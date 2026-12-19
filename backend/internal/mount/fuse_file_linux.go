//go:build linux && !android && (amd64 || arm64)

package mount

import (
	"context"
	"fmt"
	"syscall"

	"github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"
	"github.com/krrish1411/aerodrive/backend/internal/engine"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

type fuseFileNode struct {
	fs.Inode
	mgr    *Manager
	drive  string
	nodeID string
	size   uint64
}

var _ = (fs.NodeGetattrer)((*fuseFileNode)(nil))
var _ = (fs.NodeOpener)((*fuseFileNode)(nil))
var _ = (fs.NodeReader)((*fuseFileNode)(nil))

func (f *fuseFileNode) Getattr(_ context.Context, _ fs.FileHandle, out *fuse.AttrOut) syscall.Errno {
	out.Mode = 0o600 | syscall.S_IFREG
	out.Size = f.size
	return 0
}

func (f *fuseFileNode) Open(_ context.Context, _ uint32) (fs.FileHandle, uint32, syscall.Errno) {
	if f.drive == "vault" {
		if f.mgr == nil || !f.mgr.isVaultUnlocked() {
			return nil, 0, syscall.EACCES
		}
		// Prevent Linux kernel page cache from retaining decrypted Vault plaintext after lock.
		return nil, fuse.FOPEN_DIRECT_IO, 0
	}
	return nil, fuse.FOPEN_KEEP_CACHE, 0
}

func (f *fuseFileNode) Read(ctx context.Context, _ fs.FileHandle, dest []byte, off int64) (fuse.ReadResult, syscall.Errno) {
	if off >= int64(f.size) || len(dest) == 0 {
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
	data, err := engine.ReadNodeRange(ctx, node, fetcher, masterKey, off, int64(len(dest)))
	if err != nil {
		return nil, syscall.EIO
	}
	if f.mgr.cache != nil {
		f.mgr.cache.Put(cacheKey, data, f.drive == "vault")
	}
	return fuse.ReadResultData(data), 0
}
