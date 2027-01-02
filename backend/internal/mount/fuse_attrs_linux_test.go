//go:build linux && !android && (amd64 || arm64)

package mount

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/hanwen/go-fuse/v2/fuse"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestFuseApplyOwnerAndVirtualStatfs(t *testing.T) {
	var attr fuse.Attr
	applyDirAttr(&attr)
	if attr.Uid != uint32(os.Getuid()) || attr.Gid != uint32(os.Getgid()) {
		t.Fatalf("expected dir uid:gid %d:%d, got %d:%d", os.Getuid(), os.Getgid(), attr.Uid, attr.Gid)
	}
	if attr.Mode&0o755 != 0o755 {
		t.Fatalf("expected writable dir mode 0755, got %o", attr.Mode)
	}

	var st fuse.StatfsOut
	var root fuseRootNode
	if errno := root.Statfs(context.Background(), &st); errno != 0 {
		t.Fatalf("root.Statfs errno = %d", errno)
	}
	if st.Bavail == 0 || st.Blocks == 0 || st.Bsize == 0 {
		t.Fatalf("expected non-zero statfs capacity, got %+v", st)
	}
	usedPct := float64(st.Blocks-st.Bavail) / float64(st.Blocks) * 100
	if usedPct >= 5.0 {
		t.Fatalf("expected <5%% used on light/empty DB, got %.2f%%", usedPct)
	}
}

func TestFuseSetattrAndTruncate(t *testing.T) {
	var unattachedDir fuseDirNode
	var dirOut fuse.AttrOut
	now := time.Now().Truncate(time.Second)
	var dirIn fuse.SetAttrIn
	dirIn.Valid = fuse.FATTR_MTIME
	dirIn.Mtime = uint64(now.Unix())
	if errno := unattachedDir.Setattr(context.Background(), nil, &dirIn, &dirOut); errno != syscall.EACCES {
		t.Fatalf("unattached dir.Setattr errno = %d, want EACCES", errno)
	}

	ndb, err := vfs.OpenNormalDB(context.Background(), filepath.Join(t.TempDir(), "normal.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	dir := fuseDirNode{mgr: NewManager(ndb, nil, nil, nil, nil), drive: "normal", nodeID: vfs.NormalRootID}
	dirOut = fuse.AttrOut{}
	if errno := dir.Setattr(context.Background(), nil, &dirIn, &dirOut); errno != 0 {
		t.Fatalf("dir.Setattr errno = %d", errno)
	}
	if dirOut.Uid != uint32(os.Getuid()) || dirOut.Gid != uint32(os.Getgid()) {
		t.Fatalf("expected dir setattr owner %d:%d, got %d:%d", os.Getuid(), os.Getgid(), dirOut.Uid, dirOut.Gid)
	}
	if dirOut.Mtime != uint64(now.Unix()) {
		t.Fatalf("expected mtime %d, got %d", now.Unix(), dirOut.Mtime)
	}

	fh := &fuseWriteHandle{drive: "normal", ramBuf: []byte("hello world")}
	file := &fuseFileNode{drive: "normal", size: 11}
	var overflowIn fuse.SetAttrIn
	overflowIn.Valid = fuse.FATTR_SIZE
	overflowIn.Size = uint64(math.MaxInt64) + 1
	if errno := file.Setattr(context.Background(), fh, &overflowIn, &fuse.AttrOut{}); errno != syscall.EFBIG {
		t.Fatalf("overflow file.Setattr errno = %d, want EFBIG", errno)
	}
	var fIn fuse.SetAttrIn
	fIn.Valid = fuse.FATTR_SIZE
	fIn.Size = 5
	var fOut fuse.AttrOut
	if errno := file.Setattr(context.Background(), fh, &fIn, &fOut); errno != 0 {
		t.Fatalf("file.Setattr errno = %d", errno)
	}
	if fOut.Size != 5 || len(fh.ramBuf) != 5 || string(fh.ramBuf) != "hello" {
		t.Fatalf("expected truncated size 5 'hello', got out=%d buf=%q", fOut.Size, string(fh.ramBuf))
	}
}
