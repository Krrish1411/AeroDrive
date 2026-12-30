package vfs

import (
	"archive/zip"
	"bytes"
	"io"
	"testing"
)

func TestZipManifestRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	in := ZipManifest{
		FolderID:   "zip-folder-1",
		ParentID:   "root",
		FolderName: "Goa_2026",
		Entries: []ZipManifestEntry{
			{NodeID: "e-1", RelPath: "beach.jpg", Size: 12345, MimeType: "image/jpeg"},
			{NodeID: "e-2", RelPath: "sub/doc.pdf", Size: 67890, MimeType: "application/pdf"},
		},
		EmptyDirs: []string{"empty_sub"},
	}
	if err := WriteZipManifestEntry(zw, in); err != nil {
		t.Fatalf("WriteZipManifestEntry: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zw.Close: %v", err)
	}

	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatalf("zip.NewReader: %v", err)
	}
	var found bool
	for _, f := range zr.File {
		if f.Name != ZipManifestEntryName {
			continue
		}
		found = true
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open manifest: %v", err)
		}
		raw, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatalf("read manifest: %v", err)
		}
		got, err := ParseZipManifest(raw)
		if err != nil {
			t.Fatalf("ParseZipManifest: %v", err)
		}
		if got.Version != 1 || got.FolderID != in.FolderID || got.FolderName != in.FolderName ||
			len(got.Entries) != 2 || len(got.EmptyDirs) != 1 || got.EmptyDirs[0] != "empty_sub" {
			t.Fatalf("manifest mismatch: got=%+v want=%+v", got, in)
		}
	}
	if !found {
		t.Fatalf("manifest entry %q not found in zip", ZipManifestEntryName)
	}
}
