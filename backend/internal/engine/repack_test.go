package engine

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"path/filepath"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestRepackVolumeReclaimsDeadSpace(t *testing.T) {
	ctx := context.Background()
	ndb, err := vfs.OpenNormalDB(ctx, filepath.Join(t.TempDir(), "repack.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB failed: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	db := ndb.DB()

	// Build initial 4-file volume (4 x 100 KB = 400 KB).
	items := make([]UploadItem, 0, 4)
	originals := make(map[string][]byte, 4)
	for i := 0; i < 4; i++ {
		name := fmt.Sprintf("pic_%d.jpg", i)
		data := bytes.Repeat([]byte{byte('0' + i)}, 100*1024)
		items = append(items, &memUploadItem{rel: name, data: data})
		originals[name] = data
	}

	var oldVolBytes []byte
	var oldEntries []ZipEntryMeta
	err = StreamZipVolumes(ctx, items, 10*1024*1024, func(_ context.Context, _ int, r io.Reader, finalize func() ([]ZipEntryMeta, int64, error)) error {
		oldVolBytes, err = io.ReadAll(r)
		if err != nil {
			return err
		}
		oldEntries, _, err = finalize()
		return err
	})
	if err != nil {
		t.Fatalf("initial StreamZipVolumes failed: %v", err)
	}

	now := time.Now().Unix()
	_, err = db.ExecContext(ctx, `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, dead_bytes, is_encrypted, created_at)
VALUES ('VOL-OLD', 'zip_volume', 1001, 2, 300, ?, 1, 0, 0, ?)`, len(oldVolBytes), now)
	if err != nil {
		t.Fatalf("insert old blob failed: %v", err)
	}
	for _, e := range oldEntries {
		_, err = db.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, category, size_bytes, blob_id, zip_offset, zip_comp_size, zip_comp_method, is_trashed, created_at, updated_at)
VALUES (?, 'root', ?, 'zip_entry', 'photo', ?, 'VOL-OLD', ?, ?, ?, 0, ?, ?)`,
			"n-"+e.Name, e.Name, e.SizeBytes, e.DataOffset, e.CompSize, e.Method, now, now)
		if err != nil {
			t.Fatalf("insert node %s failed: %v", e.Name, err)
		}
	}

	// Delete 50% (2 of 4 entries).
	delRes, err := vfs.PermanentDelete(ctx, db, []string{"n-pic_0.jpg", "n-pic_1.jpg"}, 30)
	if err != nil {
		t.Fatalf("PermanentDelete failed: %v", err)
	}
	if len(delRes.RepackCandidates) != 1 {
		t.Fatalf("expected 1 repack candidate, got %+v", delRes)
	}

	cands, err := ListRepackCandidates(ctx, db, 30)
	if err != nil || len(cands) != 1 || cands[0].BlobID != "VOL-OLD" {
		t.Fatalf("ListRepackCandidates mismatch: %+v err=%v", cands, err)
	}

	fetcher := &memBlobFetcher{blobs: map[string][]byte{"VOL-OLD": oldVolBytes}}
	res, err := RepackVolume(ctx, db, "VOL-OLD", fetcher, nil, func(_ context.Context, _ string, r io.Reader) (string, int64, int64, int64, error) {
		newBytes, err := io.ReadAll(r)
		if err != nil {
			return "", 0, 0, 0, err
		}
		fetcher.blobs["VOL-NEW"] = newBytes
		return "VOL-NEW", 1001, 2, 301, nil
	})
	if err != nil {
		t.Fatalf("RepackVolume failed: %v", err)
	}
	if res.ActiveEntries != 2 || res.NewSizeBytes >= res.OldSizeBytes*6/10 {
		t.Fatalf("expected ~50%% smaller repacked volume with 2 active entries, got %+v", res)
	}
	if res.OldTelegramRef.MessageID != 300 {
		t.Fatalf("expected old telegram msg 300 queued for delete, got %+v", res.OldTelegramRef)
	}

	// Verify both surviving entries are 100% byte-for-byte intact in VOL-NEW.
	for _, surviving := range []string{"pic_2.jpg", "pic_3.jpg"} {
		node, err := vfs.GetNode(ctx, db, "n-"+surviving)
		if err != nil {
			t.Fatalf("surviving node missing: %v", err)
		}
		got, err := ReadNodeRange(ctx, node, fetcher, nil, 0, node.SizeBytes)
		if err != nil || !bytes.Equal(got, originals[surviving]) {
			t.Fatalf("repacked entry %s mismatch: err=%v", surviving, err)
		}
	}
}
