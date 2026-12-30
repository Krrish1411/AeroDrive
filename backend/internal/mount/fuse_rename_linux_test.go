//go:build linux && !android && (amd64 || arm64)

package mount

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestCleanFuseTelegramMeta(t *testing.T) {
	name, mimeType := cleanFuseTelegramMeta(".S4-06_Selectable_Text_2Pages.pdf.draft-7cf604bbac4ccc43.tmp", "application/octet-stream")
	if name != "S4-06_Selectable_Text_2Pages.pdf" || mimeType != "application/pdf" {
		t.Fatalf("cleanFuseTelegramMeta got (%q, %q)", name, mimeType)
	}
	craftName, craftMime := cleanFuseTelegramMeta(".S4-07_Scanned_Image_Only.pdf.pdfcraft-65c141a", "application/octet-stream")
	if craftName != "S4-07_Scanned_Image_Only.pdf" || craftMime != "application/pdf" {
		t.Fatalf("cleanFuseTelegramMeta pdfcraft got (%q, %q)", craftName, craftMime)
	}
	plainName, plainMime := cleanFuseTelegramMeta("notes.txt", "text/plain")
	if plainName != "notes.txt" || plainMime != "text/plain" {
		t.Fatalf("unexpected change for plain file: (%q, %q)", plainName, plainMime)
	}
}

func TestFuseAtomicRenamePDFReplacesTarget(t *testing.T) {
	ctx := context.Background()
	normalDB, err := vfs.OpenNormalDB(ctx, filepath.Join(t.TempDir(), "normal_rename.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = normalDB.Close() }()
	db := normalDB.DB()
	now := time.Now().Unix()

	for _, q := range []string{
		`INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, dead_bytes, is_encrypted, created_at) VALUES ('b-old', 'individual', 1, 2, 10, 100, 1, 0, 0, 1000)`,
		`INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, dead_bytes, is_encrypted, created_at) VALUES ('b-new', 'individual', 1, 2, 11, 240, 1, 0, 0, 1001)`,
		`INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, zip_offset, zip_comp_size, zip_comp_method, is_trashed, created_at, updated_at) VALUES ('dst-pdf', 'root', 'doc.pdf', 'file', 'application/pdf', 'doc', 100, 'b-old', 12, 80, 8, 0, 1000, 1000)`,
		`INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at) VALUES ('src-tmp', 'root', '.doc.pdf.draft-123.tmp', 'file', 'application/octet-stream', 'other', 240, 'b-new', 0, 1001, 1001)`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatalf("seed query failed: %v", err)
		}
	}

	thumbCh := make(chan string, 1)
	delCh := make(chan [2]int64, 1)
	mgr := NewManager(normalDB, nil, nil, NewAdapter(25, true, nil), nil)
	mgr.SetWriteHooks(WriteHooks{
		EnqueueThumb: func(_, nodeID string) {
			thumbCh <- nodeID
		},
		DeleteMessages: func(_ context.Context, chID int64, msgIDs []int) error {
			if len(msgIDs) > 0 {
				delCh <- [2]int64{chID, int64(msgIDs[0])}
			}
			return nil
		},
	})

	dirNode := &fuseDirNode{mgr: mgr, drive: "normal", nodeID: vfs.NormalRootID}
	if errno := dirNode.Rename(ctx, ".doc.pdf.draft-123.tmp", dirNode, "doc.pdf", 0); errno != 0 {
		t.Fatalf("Rename errno=%v, want 0", errno)
	}

	var blobID, mimeType, cat string
	var sizeBytes, zipOff, zipComp, zipMeth int64
	if err := db.QueryRowContext(ctx, `SELECT blob_id, size_bytes, mime_type, category, zip_offset, zip_comp_size, zip_comp_method FROM nodes WHERE id = 'dst-pdf'`).
		Scan(&blobID, &sizeBytes, &mimeType, &cat, &zipOff, &zipComp, &zipMeth); err != nil {
		t.Fatalf("query dst-pdf: %v", err)
	}
	if blobID != "b-new" || sizeBytes != 240 || mimeType != "application/pdf" || cat != "doc" || zipOff != 0 || zipComp != 0 || zipMeth != 0 {
		t.Fatalf("unexpected dst-pdf row: blob=%s size=%d mime=%s cat=%s zip=(%d,%d,%d) now=%d", blobID, sizeBytes, mimeType, cat, zipOff, zipComp, zipMeth, now)
	}
	var tmpCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE id = 'src-tmp'`).Scan(&tmpCount); err != nil {
		t.Fatalf("count src-tmp: %v", err)
	}
	if tmpCount != 0 {
		t.Fatalf("expected src-tmp to be deleted, got count=%d", tmpCount)
	}
	select {
	case got := <-thumbCh:
		if got != "dst-pdf" {
			t.Fatalf("EnqueueThumb got %q, want dst-pdf", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("expected EnqueueThumb to be called for dst-pdf")
	}
	var oldBlobCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM blobs WHERE id = 'b-old'`).Scan(&oldBlobCount); err != nil {
		t.Fatalf("count b-old: %v", err)
	}
	if oldBlobCount != 0 {
		t.Fatalf("expected b-old to be deleted from blobs, got count=%d", oldBlobCount)
	}
	select {
	case got := <-delCh:
		if got != [2]int64{1, 10} {
			t.Fatalf("DeleteMessages got %v, want [1 10]", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("expected DeleteMessages to be called for old PDF blob")
	}
}
