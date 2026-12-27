package pcsync

import (
	"bytes"
	"context"
	"io"
	"path/filepath"
	"testing"

	"github.com/krrish1411/aerodrive/backend/internal/engine"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

type repackMockFetcher struct {
	blobs map[string][]byte
}

func (f *repackMockFetcher) FetchBlobRange(_ context.Context, blobID string, offset, length int64) ([]byte, error) {
	raw, ok := f.blobs[blobID]
	if !ok || offset >= int64(len(raw)) {
		return []byte{}, nil
	}
	end := min(offset+length, int64(len(raw)))
	out := make([]byte, end-offset)
	copy(out, raw[offset:end])
	return out, nil
}

func TestRepackFolderToBundle(t *testing.T) {
	ctx := context.Background()
	ndb, err := vfs.OpenNormalDB(ctx, filepath.Join(t.TempDir(), "normal_vfs.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	db := ndb.DB()

	if _, err := vfs.CreateFolder(ctx, db, "sync-folder-1", vfs.NormalRootID, "MySyncFolder"); err != nil {
		t.Fatalf("CreateFolder: %v", err)
	}
	blobs := map[string][]byte{
		"b1": []byte("alpha file bytes 111"),
		"b2": []byte("beta file bytes 2222"),
		"b3": []byte("gamma file bytes 333"),
	}
	for i, id := range []string{"b1", "b2", "b3"} {
		_, err = db.ExecContext(ctx, `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, blake3_hash, ref_count, dead_bytes, is_encrypted, created_at)
VALUES (?, 'individual', 100, 1, ?, ?, ?, 1, 0, 0, 1)`, id, i+10, len(blobs[id]), "hash-"+id)
		if err != nil {
			t.Fatalf("insert blob %s: %v", id, err)
		}
		_, err = db.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at)
VALUES (?, 'sync-folder-1', ?, 'file', 'text/plain', 'doc', ?, ?, 0, 1, 1)`, "n-"+id, id+".txt", len(blobs[id]), id)
		if err != nil {
			t.Fatalf("insert node %s: %v", id, err)
		}
	}

	fetcher := &repackMockFetcher{blobs: blobs}
	var deleted []vfs.TelegramBlobRef
	count, err := RepackFolderToBundle(
		ctx, db, "sync-folder-1", fetcher,
		func(_ context.Context, _ string, r io.Reader) (CommittedBundle, error) {
			var buf bytes.Buffer
			if _, cpErr := io.Copy(&buf, r); cpErr != nil {
				return CommittedBundle{}, cpErr
			}
			blobs["zip-1"] = buf.Bytes()
			return CommittedBundle{BlobID: "zip-1", ChannelID: 100, TopicID: 1, MessageID: 99, SizeBytes: int64(buf.Len())}, nil
		},
		func(_ context.Context, refs []vfs.TelegramBlobRef) {
			deleted = append(deleted, refs...)
		},
		nil,
	)
	if err != nil {
		t.Fatalf("RepackFolderToBundle: %v", err)
	}
	if count != 3 {
		t.Fatalf("expected 3 repacked files, got %d", count)
	}
	if len(deleted) != 3 {
		t.Fatalf("expected 3 old blobs deleted, got %d", len(deleted))
	}

	var zipBlobCount, oldBlobCount int
	_ = db.QueryRowContext(ctx, `SELECT COUNT(1) FROM blobs WHERE kind = 'zip_volume'`).Scan(&zipBlobCount)
	_ = db.QueryRowContext(ctx, `SELECT COUNT(1) FROM blobs WHERE kind = 'individual'`).Scan(&oldBlobCount)
	if zipBlobCount != 1 || oldBlobCount != 0 {
		t.Fatalf("expected 1 zip_volume and 0 individual blobs, got zip=%d old=%d", zipBlobCount, oldBlobCount)
	}

	n1, err := vfs.GetNode(ctx, db, "n-b1")
	if err != nil || n1.NodeType != "zip_entry" {
		t.Fatalf("expected n-b1 to become zip_entry, got %+v err=%v", n1, err)
	}
	got, err := engine.ReadNodeRange(ctx, n1, fetcher, nil, 0, n1.SizeBytes)
	if err != nil || string(got) != "alpha file bytes 111" {
		t.Fatalf("expected readable zip_entry bytes, got %q err=%v", got, err)
	}
}
