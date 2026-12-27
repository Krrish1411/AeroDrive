//go:build linux && !android && (amd64 || arm64)

package mount

import (
	"context"
	"os"
	"syscall"

	"github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"
)

var (
	currentUID = uint32(os.Getuid())
	currentGID = uint32(os.Getgid())
)

func applyOwner(attr *fuse.Attr) {
	attr.Uid = currentUID
	attr.Gid = currentGID
}

func applyDirAttr(attr *fuse.Attr) {
	attr.Mode = syscall.S_IFDIR | 0o755
	applyOwner(attr)
}

func applyFileAttr(attr *fuse.Attr, size uint64) {
	attr.Mode = syscall.S_IFREG | 0o644
	attr.Size = size
	applyOwner(attr)
}

func fillVirtualStatfs(out *fuse.StatfsOut) {
	const blockSize = 4096
	// Report generous virtual capacity (1 TB total / 512 GB free) so Nautilus/Dolphin permit writes.
	const totalBlocks = uint64(1<<40) / blockSize
	const freeBlocks = uint64(512<<30) / blockSize
	out.Blocks = totalBlocks
	out.Bfree = freeBlocks
	out.Bavail = freeBlocks
	out.Files = 1_000_000
	out.Ffree = 900_000
	out.Bsize = blockSize
	out.NameLen = 255
	out.Frsize = blockSize
}

var _ = (fs.NodeStatfser)((*fuseRootNode)(nil))
var _ = (fs.NodeStatfser)((*fuseDirNode)(nil))
var _ = (fs.NodeSetattrer)((*fuseDirNode)(nil))
var _ = (fs.NodeSetattrer)((*fuseFileNode)(nil))

func (r *fuseRootNode) Statfs(_ context.Context, out *fuse.StatfsOut) syscall.Errno {
	fillVirtualStatfs(out)
	return 0
}

func (d *fuseDirNode) Statfs(_ context.Context, out *fuse.StatfsOut) syscall.Errno {
	fillVirtualStatfs(out)
	return 0
}

func (d *fuseDirNode) Setattr(_ context.Context, _ fs.FileHandle, in *fuse.SetAttrIn, out *fuse.AttrOut) syscall.Errno {
	applyDirAttr(&out.Attr)
	if mtime, ok := in.GetMTime(); ok {
		out.Mtime = uint64(mtime.Unix())
	}
	return 0
}

func (f *fuseFileNode) Setattr(_ context.Context, fh fs.FileHandle, in *fuse.SetAttrIn, out *fuse.AttrOut) syscall.Errno {
	if sz, ok := in.GetSize(); ok {
		if wfh, okW := fh.(*fuseWriteHandle); okW && wfh != nil {
			if errno := wfh.truncateTo(int64(sz)); errno != 0 {
				return errno
			}
		}
		f.size = sz
		out.Size = sz
	} else {
		out.Size = f.size
	}
	applyFileAttr(&out.Attr, out.Size)
	if mtime, ok := in.GetMTime(); ok {
		out.Mtime = uint64(mtime.Unix())
	}
	return 0
}
