package pcsync

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestSyncUploaderCloseRaceAndShouldIgnoreRelative(t *testing.T) {
	dir := t.TempDir()
	fp := filepath.Join(dir, "doc.txt")
	if err := os.WriteFile(fp, []byte("hello"), 0o600); err != nil {
		t.Fatalf("write file: %v", err)
	}
	u := NewSyncUploader(nil, func(_ context.Context, _ SyncFolder, _, _ string, _ int64) (string, bool, error) {
		time.Sleep(10 * time.Millisecond)
		return "n1", false, nil
	}, nil)

	// M2-H25: concurrent HandleFileReady + Close must never panic with WaitGroup misuse.
	var wg sync.WaitGroup
	folder := SyncFolder{ID: "f1", LocalPath: dir, Drive: "normal"}
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			u.HandleFileReady(folder, fp)
		}()
	}
	time.Sleep(5 * time.Millisecond)
	u.Close()
	wg.Wait()

	// M2-M13: relative path without ignored segment must NOT be ignored.
	if ShouldIgnorePath("photos/vacation.jpg") {
		t.Fatal("M2-M13: normal relative path must not be ignored")
	}
	if !ShouldIgnorePath("sub/node_modules/pkg.js") {
		t.Fatal("M2-M13: node_modules relative path must be ignored")
	}

	// M-M16: case-insensitive ZIP entry dedup.
	seen := make(map[string]int)
	if g := dedupPCSyncZipName("Photo.JPG", seen); g != "Photo.JPG" {
		t.Fatalf("got %q", g)
	}
	if g := dedupPCSyncZipName("photo.jpg", seen); g != "photo (2).jpg" {
		t.Fatalf("M-M16: got %q, want photo (2).jpg", g)
	}
}
