//go:build linux && !android && (amd64 || arm64)

package mount

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"
)

var (
	currentUID = uint32(os.Getuid())
	currentGID = uint32(os.Getgid())
)

func inferMountCategory(name, mimeType string) string {
	lm := strings.ToLower(mimeType)
	if strings.HasPrefix(lm, "image/") {
		return "photo"
	}
	if strings.HasPrefix(lm, "video/") {
		return "video"
	}
	if strings.HasPrefix(lm, "audio/") {
		return "audio"
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg", ".png", ".webp", ".gif", ".bmp", ".heic", ".avif":
		return "photo"
	case ".mp4", ".m4v", ".mov", ".webm", ".mkv", ".avi", ".3gp":
		return "video"
	case ".mp3", ".m4a", ".wav", ".ogg", ".flac", ".aac", ".opus":
		return "audio"
	case ".pdf", ".doc", ".docx", ".txt", ".md", ".csv", ".xls", ".xlsx", ".ppt", ".pptx", ".rtf":
		return "doc"
	case ".zip", ".rar", ".7z", ".tar", ".gz", ".bz2", ".xz", ".zst":
		return "archive"
	default:
		return "other"
	}
}

func applyOwner(attr *fuse.Attr) {
	attr.Uid = currentUID
	attr.Gid = currentGID
}

func applyTimestamps(attr *fuse.Attr, mtime uint64) {
	mt := mtime
	if mt == 0 {
		mt = uint64(time.Now().Unix())
	}
	attr.Atime = mt
	attr.Mtime = mt
	attr.Ctime = mt
}

func applyDirAttr(attr *fuse.Attr) {
	applyDirAttrWithTime(attr, 0)
}

func applyDirAttrWithTime(attr *fuse.Attr, mtime uint64) {
	attr.Mode = syscall.S_IFDIR | 0o755
	attr.Blksize = 4096
	applyOwner(attr)
	applyTimestamps(attr, mtime)
}

func applyFileAttr(attr *fuse.Attr, size uint64) {
	applyFileAttrWithTime(attr, size, 0)
}

func applyFileAttrWithTime(attr *fuse.Attr, size, mtime uint64) {
	attr.Mode = syscall.S_IFREG | 0o644
	attr.Size = size
	attr.Blksize = 4096
	attr.Blocks = (size + 511) / 512
	applyOwner(attr)
	applyTimestamps(attr, mtime)
}

func fillVirtualStatfs(ctx context.Context, mgr *Manager, drive string, out *fuse.StatfsOut) {
	const blockSize = 4096
	const baseTotalBytes = uint64(1 << 40)
	var usedBytes uint64
	sumDrive := func(d string) {
		if mgr == nil {
			return
		}
		db := mgr.driveDB(d)
		if db == nil {
			return
		}
		var n int64
		if err := db.QueryRowContext(ctx, `SELECT COALESCE(SUM(size_bytes), 0) FROM nodes WHERE node_type != 'folder' AND is_trashed = 0`).Scan(&n); err == nil && n > 0 {
			usedBytes += uint64(n)
		}
	}
	if drive == "normal" || drive == "vault" {
		sumDrive(drive)
	} else {
		sumDrive("normal")
		if mgr != nil && mgr.isVaultUnlocked() {
			sumDrive("vault")
		}
	}
	totalBytes := baseTotalBytes
	if usedBytes >= baseTotalBytes/2 {
		totalBytes = usedBytes + uint64(512<<30)
	}
	freeBytes := totalBytes - usedBytes
	out.Blocks = totalBytes / blockSize
	out.Bfree = freeBytes / blockSize
	out.Bavail = out.Bfree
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

func (r *fuseRootNode) Statfs(ctx context.Context, out *fuse.StatfsOut) syscall.Errno {
	fillVirtualStatfs(ctx, r.mgr, "", out)
	return 0
}

func (d *fuseDirNode) Statfs(ctx context.Context, out *fuse.StatfsOut) syscall.Errno {
	fillVirtualStatfs(ctx, d.mgr, d.drive, out)
	return 0
}

func (d *fuseDirNode) Setattr(ctx context.Context, _ fs.FileHandle, in *fuse.SetAttrIn, out *fuse.AttrOut) syscall.Errno {
	var mt uint64
	if mtime, ok := in.GetMTime(); ok {
		if d.mgr == nil || (d.drive == "vault" && !d.mgr.isVaultUnlocked()) {
			return syscall.EACCES
		}
		db := d.mgr.driveDB(d.drive)
		if db == nil {
			return syscall.EACCES
		}
		if _, err := db.ExecContext(ctx, `UPDATE nodes SET updated_at = ? WHERE id = ?`, mtime.Unix(), d.nodeID); err != nil {
			return syscall.EIO
		}
		mt = uint64(mtime.Unix())
		d.mgr.notifyChanged(ctx, d.drive)
	}
	applyDirAttrWithTime(&out.Attr, mt)
	return 0
}

func (f *fuseFileNode) Setattr(ctx context.Context, fh fs.FileHandle, in *fuse.SetAttrIn, out *fuse.AttrOut) syscall.Errno {
	var sz, mt uint64
	if newSz, ok := in.GetSize(); ok {
		if newSz > math.MaxInt64 {
			return syscall.EFBIG
		}
		if wfh, okW := fh.(*fuseWriteHandle); okW && wfh != nil {
			if errno := wfh.truncateTo(ctx, int64(newSz)); errno != 0 {
				return errno
			}
		} else {
			tmpFH, _, openErr := f.Open(ctx, syscall.O_RDWR)
			if openErr != 0 {
				return openErr
			}
			wfh, okW := tmpFH.(*fuseWriteHandle)
			if !okW || wfh == nil {
				return syscall.EIO
			}
			if errno := wfh.truncateTo(ctx, int64(newSz)); errno != 0 {
				_ = wfh.Release(ctx)
				return errno
			}
			if errno := wfh.Release(ctx); errno != 0 {
				return errno
			}
		}
		f.mu.Lock()
		f.size = newSz
		sz = f.size
		mt = f.mtime
		f.mu.Unlock()
	} else {
		f.mu.RLock()
		sz = f.size
		mt = f.mtime
		f.mu.RUnlock()
	}
	if mtime, ok := in.GetMTime(); ok {
		if f.mgr == nil || (f.drive == "vault" && !f.mgr.isVaultUnlocked()) {
			return syscall.EACCES
		}
		db := f.mgr.driveDB(f.drive)
		if db == nil {
			return syscall.EACCES
		}
		if _, err := db.ExecContext(ctx, `UPDATE nodes SET updated_at = ? WHERE id = ?`, mtime.Unix(), f.nodeID); err != nil {
			return syscall.EIO
		}
		mt = uint64(mtime.Unix())
		f.mu.Lock()
		f.mtime = mt
		f.mu.Unlock()
		f.mgr.notifyChanged(ctx, f.drive)
	}
	applyFileAttrWithTime(&out.Attr, sz, mt)
	return 0
}
