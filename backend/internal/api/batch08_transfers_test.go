package api

import (
	"archive/zip"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestInspectLocalDirSkipsSymlinks(t *testing.T) {
	dir := t.TempDir()
	realFile := filepath.Join(dir, "real.txt")
	if err := os.WriteFile(realFile, []byte("hello"), 0o600); err != nil {
		t.Fatalf("write real: %v", err)
	}
	outsideFile := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("secret-payload"), 0o600); err != nil {
		t.Fatalf("write outside: %v", err)
	}
	symPath := filepath.Join(dir, "link.txt")
	if err := os.Symlink(outsideFile, symPath); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	cnt, total := inspectLocalDirStats(dir)
	if cnt != 1 || total != 5 {
		t.Fatalf("expected only real.txt (1 file, 5 bytes), got cnt=%d total=%d", cnt, total)
	}
}

func TestReadSpoolZipEntriesPreservesExtOnDuplicate(t *testing.T) {
	spool, err := newZipSpoolTarget("normal", "b08-dup-*.zip", 32, t.TempDir())
	if err != nil {
		t.Fatalf("newZipSpoolTarget: %v", err)
	}
	defer spool.closeFn()
	zw := zip.NewWriter(spool.writer)
	for _, content := range []string{"one", "two"} {
		fw, _ := zw.CreateHeader(&zip.FileHeader{Name: "sub/photo.jpg", Method: zip.Store})
		_, _ = fw.Write([]byte(content))
	}
	_ = zw.Close()
	entries, _, _, err := readSpoolZipEntries(spool, vfs.ZipManifestEntryName)
	if err != nil || len(entries) != 2 {
		t.Fatalf("expected 2 entries, got %d err=%v", len(entries), err)
	}
	if entries[0].name != "sub/photo.jpg" || entries[1].name != "sub/photo_2.jpg" {
		t.Fatalf("expected sub/photo.jpg and sub/photo_2.jpg, got %q and %q", entries[0].name, entries[1].name)
	}
}

func TestDedupZipEntryPathReservesManifestName(t *testing.T) {
	seen := map[string]int{strings.ToLower(vfs.ZipManifestEntryName): 1}
	got := dedupZipEntryPath(seen, vfs.ZipManifestEntryName)
	if strings.EqualFold(got, vfs.ZipManifestEntryName) {
		t.Fatalf("expected reserved manifest name renamed, got %q", got)
	}
}

func TestSanitizeZipRelPathCapsDepth(t *testing.T) {
	segs := make([]string, 50)
	for i := range segs {
		segs[i] = "d"
	}
	segs[49] = "leaf.txt"
	got := sanitizeZipRelPath(strings.Join(segs, "/"))
	parts := strings.Split(got, "/")
	if len(parts) > maxZipFolderDepth {
		t.Fatalf("expected depth <= %d, got %d", maxZipFolderDepth, len(parts))
	}
	if parts[len(parts)-1] != "leaf.txt" {
		t.Fatalf("expected leaf filename preserved, got %q", parts[len(parts)-1])
	}
}

func TestInsertEmptySubfoldersCaseInsensitive(t *testing.T) {
	ctx := context.Background()
	ndb, err := vfs.OpenNormalDB(ctx, filepath.Join(t.TempDir(), "b08_empty.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	tx, err := ndb.DB().BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin tx: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := insertEmptySubfolders(ctx, tx, vfs.NormalRootID, []string{"Docs/a", "docs/b"}, time.Now().Unix()); err != nil {
		t.Fatalf("insertEmptySubfolders: %v", err)
	}
	_ = tx.Commit()
	var docsCnt int
	_ = ndb.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE parent_id = ? AND LOWER(name) = 'docs'`, vfs.NormalRootID).Scan(&docsCnt)
	if docsCnt != 1 {
		t.Fatalf("expected 1 case-insensitive Docs folder, got %d", docsCnt)
	}
}

type failingZipWriter struct{}

func (failingZipWriter) Write([]byte) (int, error) {
	return 0, bytes.ErrTooLarge
}

func TestWriteZipBundleManifestReturnsWriterError(t *testing.T) {
	zw := zip.NewWriter(failingZipWriter{})
	if err := writeZipBundleManifest(zw, "f1", "root", "bundle", nil, nil); err == nil {
		t.Fatalf("expected error writing manifest into failing zip.Writer")
	}
}
