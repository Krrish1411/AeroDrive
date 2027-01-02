package api

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestLocalDirZipUploadCommitsValidOffsets(t *testing.T) {
	_, _, srv, cleanup := setupTestServer(t)
	defer cleanup()

	srcDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(srcDir, "hello.txt"), []byte("hello aerodrive"), 0o600); err != nil {
		t.Fatalf("write hello.txt: %v", err)
	}
	subDir := filepath.Join(srcDir, "sub")
	if err := os.MkdirAll(subDir, 0o700); err != nil {
		t.Fatalf("mkdir sub: %v", err)
	}
	if err := os.WriteFile(filepath.Join(subDir, "nested.txt"), []byte("nested payload"), 0o600); err != nil {
		t.Fatalf("write nested.txt: %v", err)
	}

	var uploadedZip []byte
	srv.commitVol = func(_ context.Context, _ string, r io.Reader) (string, int64, int64, int64, error) {
		var err error
		uploadedZip, err = io.ReadAll(r)
		return "chat1:99", 1, 0, 99, err
	}

	filePaths := []string{
		filepath.Join(srcDir, "hello.txt"),
		filepath.Join(subDir, "nested.txt"),
	}
	srv.runLocalDirZipUpload("zip-node-1", "normal", vfs.NormalRootID, srcDir, "myfolder.zip", srv.normalDB.DB(), nil, 0, filePaths, nil)

	var blobID, blobKind string
	var blobSize int64
	if err := srv.normalDB.DB().QueryRow(`SELECT id, kind, size_bytes FROM blobs WHERE id = 'chat1:99'`).Scan(&blobID, &blobKind, &blobSize); err != nil {
		t.Fatalf("blob row missing: %v", err)
	}
	if blobKind != "zip_volume" || blobSize != int64(len(uploadedZip)) {
		t.Fatalf("unexpected blob: kind=%s size=%d want=%d", blobKind, blobSize, len(uploadedZip))
	}

	var folderBlob string
	if err := srv.normalDB.DB().QueryRow(`SELECT blob_id FROM nodes WHERE id = 'zip-node-1' AND node_type = 'zip_folder'`).Scan(&folderBlob); err != nil || folderBlob != "chat1:99" {
		t.Fatalf("zip_folder missing or wrong blob_id=%q err=%v", folderBlob, err)
	}

	var subFolderID string
	if err := srv.normalDB.DB().QueryRow(`SELECT id FROM nodes WHERE parent_id = 'zip-node-1' AND name = 'sub' AND node_type = 'folder'`).Scan(&subFolderID); err != nil {
		t.Fatalf("nested subfolder 'sub' missing: %v", err)
	}

	rows, err := srv.normalDB.DB().Query(`SELECT name, zip_offset, zip_comp_size FROM nodes WHERE parent_id IN ('zip-node-1', ?) AND node_type = 'zip_entry'`, subFolderID)
	if err != nil {
		t.Fatalf("query zip_entry: %v", err)
	}
	defer func() { _ = rows.Close() }()

	got := make(map[string]string)
	for rows.Next() {
		var name string
		var off, sz int64
		if err := rows.Scan(&name, &off, &sz); err != nil {
			t.Fatalf("scan zip_entry: %v", err)
		}
		if off <= 0 || sz <= 0 || off+sz > int64(len(uploadedZip)) {
			t.Fatalf("invalid offset/size for %s: off=%d sz=%d total=%d", name, off, sz, len(uploadedZip))
		}
		got[name] = string(uploadedZip[off : off+sz])
	}
	if got["hello.txt"] != "hello aerodrive" || got["nested.txt"] != "nested payload" {
		t.Fatalf("unexpected extracted payloads: %+v", got)
	}
}
