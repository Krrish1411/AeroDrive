//go:build linux && !android && (amd64 || arm64)

package mount

import (
	"context"
	"hash/fnv"
	"syscall"

	"github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func stableIno(drive, id string) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(drive + ":" + id))
	v := h.Sum64()
	if v == 0 {
		return 1
	}
	return v
}

type fuseRootNode struct {
	fs.Inode
	mgr *Manager
}

var _ = (fs.NodeGetattrer)((*fuseRootNode)(nil))
var _ = (fs.NodeReaddirer)((*fuseRootNode)(nil))
var _ = (fs.NodeLookuper)((*fuseRootNode)(nil))

func (r *fuseRootNode) Getattr(_ context.Context, _ fs.FileHandle, out *fuse.AttrOut) syscall.Errno {
	applyDirAttr(&out.Attr)
	return 0
}

func (r *fuseRootNode) Readdir(_ context.Context) (fs.DirStream, syscall.Errno) {
	entries := r.mgr.adapter.RootEntries(r.mgr.isVaultUnlocked())
	list := make([]fuse.DirEntry, 0, len(entries))
	for _, name := range entries {
		ino := stableIno("root", name)
		switch name {
		case NormalMountDir:
			ino = stableIno("normal", vfs.NormalRootID)
		case VaultMountDir:
			ino = stableIno("vault", vfs.VaultRootID)
		}
		list = append(list, fuse.DirEntry{
			Name: name,
			Mode: syscall.S_IFDIR,
			Ino:  ino,
		})
	}
	return fs.NewListDirStream(list), 0
}

func (r *fuseRootNode) Lookup(ctx context.Context, name string, out *fuse.EntryOut) (*fs.Inode, syscall.Errno) {
	switch name {
	case NormalMountDir:
		child := &fuseDirNode{mgr: r.mgr, drive: "normal", nodeID: vfs.NormalRootID}
		applyDirAttr(&out.Attr)
		return r.NewInode(ctx, child, fs.StableAttr{Mode: syscall.S_IFDIR, Ino: stableIno("normal", vfs.NormalRootID)}), 0
	case VaultMountDir:
		if !r.mgr.isVaultUnlocked() {
			return nil, syscall.ENOENT
		}
		child := &fuseDirNode{mgr: r.mgr, drive: "vault", nodeID: vfs.VaultRootID}
		applyDirAttr(&out.Attr)
		return r.NewInode(ctx, child, fs.StableAttr{Mode: syscall.S_IFDIR, Ino: stableIno("vault", vfs.VaultRootID)}), 0
	default:
		return nil, syscall.ENOENT
	}
}
