package pcsync

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestAddFolderRejectsFuseMountOverlap(t *testing.T) {
	ctx := context.Background()
	ldb, err := vfs.OpenLocalDB(ctx, filepath.Join(t.TempDir(), "local_state.db"))
	if err != nil {
		t.Fatalf("OpenLocalDB: %v", err)
	}
	defer func() { _ = ldb.Close() }()

	parent := t.TempDir()
	mp := filepath.Join(parent, "AeroDrive")
	vaultSub := filepath.Join(mp, "Encrypted Vault")
	if err := os.MkdirAll(vaultSub, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	fw, err := NewFolderWatcher(ldb.DB(), 40*time.Millisecond, nil)
	if err != nil {
		t.Fatalf("NewFolderWatcher: %v", err)
	}
	defer func() { _ = fw.Close() }()
	fw.SetMountPointProvider(func() string { return mp })

	for _, candidate := range []string{mp, vaultSub, parent} {
		if _, err := fw.AddFolder(ctx, candidate, vfs.NormalRootID, "normal"); err == nil || !strings.Contains(err.Error(), "ERR_FUSE_MOUNT_OVERLAP") {
			t.Fatalf("expected ERR_FUSE_MOUNT_OVERLAP for %s, got err=%v", candidate, err)
		}
	}

	safe := filepath.Join(parent, "SafeDocs")
	if err := os.MkdirAll(safe, 0o700); err != nil {
		t.Fatalf("mkdir safe: %v", err)
	}
	if _, err := fw.AddFolder(ctx, safe, vfs.NormalRootID, "normal"); err != nil {
		t.Fatalf("expected non-overlapping folder %s to succeed, got %v", safe, err)
	}
}
