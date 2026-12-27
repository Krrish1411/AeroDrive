package engine

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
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

func TestRepackDuplicateBasenamesAndEncryptedVaultVolume(t *testing.T) {
	ctx := context.Background()
	ndb, err := vfs.OpenNormalDB(ctx, filepath.Join(t.TempDir(), "vault_repack.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB failed: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	db := ndb.DB()

	masterKey := make([]byte, crypto.VaultKeySize)
	_, _ = rand.Read(masterKey)

	// Two active entries share identical basename "photo.jpg" with distinct contents.
	dataA := bytes.Repeat([]byte{0xAA}, 64*1024)
	dataB := bytes.Repeat([]byte{0xBB}, 64*1024)
	items := []UploadItem{
		&memUploadItem{rel: "2025/photo.jpg", data: dataA},
		&memUploadItem{rel: "2026/photo.jpg", data: dataB},
	}

	var plainVol []byte
	var entries []ZipEntryMeta
	err = StreamZipVolumes(ctx, items, 10*1024*1024, func(_ context.Context, _ int, r io.Reader, finalize func() ([]ZipEntryMeta, int64, error)) error {
		plainVol, err = io.ReadAll(r)
		if err != nil {
			return err
		}
		entries, _, err = finalize()
		return err
	})
	if err != nil {
		t.Fatalf("initial StreamZipVolumes failed: %v", err)
	}

	encR, err := crypto.NewADVCEncryptReader(bytes.NewReader(plainVol), masterKey)
	if err != nil {
		t.Fatalf("NewADVCEncryptReader failed: %v", err)
	}
	encVol, err := io.ReadAll(encR)
	if err != nil {
		t.Fatalf("ReadAll encVol failed: %v", err)
	}

	now := time.Now().Unix()
	_, err = db.ExecContext(ctx, `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, dead_bytes, is_encrypted, created_at)
VALUES ('V-OLD', 'vault_volume', 1001, 3, 400, ?, 1, 0, 1, ?)`, len(encVol), now)
	if err != nil {
		t.Fatalf("insert vault blob failed: %v", err)
	}
	ids := []string{"id-2025", "id-2026"}
	for i, e := range entries {
		_, err = db.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, category, size_bytes, blob_id, zip_offset, zip_comp_size, zip_comp_method, is_trashed, created_at, updated_at)
VALUES (?, 'root', 'photo.jpg', 'zip_entry', 'photo', ?, 'V-OLD', ?, ?, ?, 0, ?, ?)`,
			ids[i], e.SizeBytes, e.DataOffset, e.CompSize, e.Method, now, now)
		if err != nil {
			t.Fatalf("insert node %s failed: %v", ids[i], err)
		}
	}

	fetcher := &memBlobFetcher{blobs: map[string][]byte{"V-OLD": encVol}}

	// Missing key on encrypted volume MUST fail closed with ErrVaultLocked.
	if _, err := RepackVolume(ctx, db, "V-OLD", fetcher, nil, func(context.Context, string, io.Reader) (string, int64, int64, int64, error) {
		return "BAD", 0, 0, 0, nil
	}); !errors.Is(err, crypto.ErrVaultLocked) {
		t.Fatalf("expected ErrVaultLocked without key, got %v", err)
	}

	var newCipher []byte
	res, err := RepackVolume(ctx, db, "V-OLD", fetcher, masterKey, func(_ context.Context, _ string, r io.Reader) (string, int64, int64, int64, error) {
		newCipher, err = io.ReadAll(r)
		if err != nil {
			return "", 0, 0, 0, err
		}
		fetcher.blobs["V-NEW"] = newCipher
		return "V-NEW", 1001, 3, 401, nil
	})
	if err != nil {
		t.Fatalf("RepackVolume vault failed: %v", err)
	}
	if !bytes.HasPrefix(newCipher, []byte("ADVC0002")) {
		t.Fatalf("repacked vault volume missing ADVC0002 header")
	}
	if res.ActiveEntries != 2 || res.NewSizeBytes != int64(len(newCipher)) {
		t.Fatalf("unexpected repack vault result: %+v cipherLen=%d", res, len(newCipher))
	}

	nA, _ := vfs.GetNode(ctx, db, "id-2025")
	nB, _ := vfs.GetNode(ctx, db, "id-2026")
	gotA, errA := ReadNodeRange(ctx, nA, fetcher, masterKey, 0, nA.SizeBytes)
	gotB, errB := ReadNodeRange(ctx, nB, fetcher, masterKey, 0, nB.SizeBytes)
	if errA != nil || errB != nil || !bytes.Equal(gotA, dataA) || !bytes.Equal(gotB, dataB) {
		t.Fatalf("duplicate-basename vault entries corrupted after repack: errA=%v errB=%v", errA, errB)
	}
}

func TestRepackVolumeCleansParentAndTrashedFK(t *testing.T) {
	ctx := context.Background()
	ndb, err := vfs.OpenNormalDB(ctx, filepath.Join(t.TempDir(), "fk_repack.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB failed: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	db := ndb.DB()

	items := []UploadItem{
		&memUploadItem{rel: "keep.txt", data: bytes.Repeat([]byte("A"), 16*1024)},
		&memUploadItem{rel: "trash.txt", data: bytes.Repeat([]byte("B"), 16*1024)},
	}
	var oldVol []byte
	var entries []ZipEntryMeta
	if err := StreamZipVolumes(ctx, items, 10*1024*1024, func(_ context.Context, _ int, r io.Reader, fin func() ([]ZipEntryMeta, int64, error)) error {
		oldVol, err = io.ReadAll(r)
		if err != nil {
			return err
		}
		entries, _, err = fin()
		return err
	}); err != nil {
		t.Fatalf("StreamZipVolumes: %v", err)
	}
	now := time.Now().Unix()
	if _, err := db.ExecContext(ctx, `INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, dead_bytes, is_encrypted, created_at) VALUES ('VOL-FK', 'zip_volume', 1001, 2, 500, ?, 1, 100, 0, ?)`, len(oldVol), now); err != nil {
		t.Fatalf("insert blob: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at) VALUES ('zf-1', 'root', 'Pack', 'zip_folder', 'other', ?, 'VOL-FK', 0, ?, ?)`, len(oldVol), now, now); err != nil {
		t.Fatalf("insert zip_folder: %v", err)
	}
	for i, e := range entries {
		trashed := 0
		if i == 1 {
			trashed = 1
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, category, size_bytes, blob_id, zip_offset, zip_comp_size, zip_comp_method, is_trashed, created_at, updated_at) VALUES (?, 'zf-1', ?, 'zip_entry', 'doc', ?, 'VOL-FK', ?, ?, ?, ?, ?, ?)`,
			fmt.Sprintf("e-%d", i), e.Name, e.SizeBytes, e.DataOffset, e.CompSize, e.Method, trashed, now, now); err != nil {
			t.Fatalf("insert entry: %v", err)
		}
	}
	fetcher := &memBlobFetcher{blobs: map[string][]byte{"VOL-FK": oldVol}}
	res, err := RepackVolume(ctx, db, "VOL-FK", fetcher, nil, func(_ context.Context, _ string, r io.Reader) (string, int64, int64, int64, error) {
		b, rErr := io.ReadAll(r)
		fetcher.blobs["VOL-FK-NEW"] = b
		return "VOL-FK-NEW", 1001, 2, 501, rErr
	})
	if err != nil {
		t.Fatalf("RepackVolume FK failed: %v", err)
	}
	if res.ActiveEntries != 1 {
		t.Fatalf("expected 1 active entry, got %+v", res)
	}
	var parentBlob string
	if err := db.QueryRowContext(ctx, `SELECT blob_id FROM nodes WHERE id = 'zf-1'`).Scan(&parentBlob); err != nil || parentBlob != "VOL-FK-NEW" {
		t.Fatalf("zip_folder blob_id not updated: %q err=%v", parentBlob, err)
	}
}

func TestRepackFolderTreeMixedAndEmpty(t *testing.T) {
	ctx := context.Background()
	ndb, err := vfs.OpenNormalDB(ctx, filepath.Join(t.TempDir(), "tree_repack.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB failed: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	db := ndb.DB()
	now := time.Now().Unix()

	// Seed an old zip_folder whose only zip_entry is trashed, plus a new loose file.
	oldZip := bytes.Repeat([]byte("Z"), 1024)
	looseData := bytes.Repeat([]byte("L"), 4096)
	_, _ = db.ExecContext(ctx, `INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, dead_bytes, is_encrypted, created_at) VALUES ('OLD-Z', 'zip_volume', 1001, 2, 600, ?, 1, 512, 0, ?)`, len(oldZip), now)
	_, _ = db.ExecContext(ctx, `INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, dead_bytes, is_encrypted, created_at) VALUES ('LOOSE-1', 'individual', 1001, 2, 601, ?, 1, 0, 0, ?)`, len(looseData), now)
	_, _ = db.ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at) VALUES ('zf-mix', 'root', 'Mix', 'zip_folder', 'other', ?, 'OLD-Z', 0, ?, ?)`, len(oldZip), now, now)
	_, _ = db.ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at) VALUES ('t-old', 'zf-mix', 'gone.txt', 'zip_entry', 'doc', 100, 'OLD-Z', 1, ?, ?)`, now, now)
	_, _ = db.ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at) VALUES ('f-new', 'zf-mix', 'new.bin', 'file', 'other', ?, 'LOOSE-1', 0, ?, ?)`, len(looseData), now, now)

	fetcher := &memBlobFetcher{blobs: map[string][]byte{"OLD-Z": oldZip, "LOOSE-1": looseData}}
	res, err := RepackFolderTree(ctx, db, "zf-mix", "normal", fetcher, nil, func(_ context.Context, _ string, r io.Reader) (string, int64, int64, int64, error) {
		b, rErr := io.ReadAll(r)
		fetcher.blobs["NEW-Z"] = b
		return "NEW-Z", 1001, 2, 602, rErr
	}, nil)
	if err != nil {
		t.Fatalf("RepackFolderTree mixed failed: %v", err)
	}
	if res.ActiveEntries != 1 || res.NewBlobID != "NEW-Z" || len(res.OldTelegramRefs) != 2 {
		t.Fatalf("unexpected mixed repack result: %+v", res)
	}
	n, _ := vfs.GetNode(ctx, db, "f-new")
	got, err := ReadNodeRange(ctx, n, fetcher, nil, 0, n.SizeBytes)
	if err != nil || !bytes.Equal(got, looseData) {
		t.Fatalf("repacked loose file mismatch: err=%v", err)
	}

	// Now trash the sole remaining file and repack -> downgrades to empty folder cleanly.
	_, _ = db.ExecContext(ctx, `UPDATE nodes SET is_trashed = 1 WHERE id = 'f-new'`)
	emptyRes, err := RepackFolderTree(ctx, db, "zf-mix", "normal", fetcher, nil, nil, nil)
	if err != nil {
		t.Fatalf("RepackFolderTree empty failed: %v", err)
	}
	if emptyRes.ActiveEntries != 0 || len(emptyRes.OldTelegramRefs) != 1 {
		t.Fatalf("unexpected empty repack result: %+v", emptyRes)
	}
	var nt string
	var bNull sql.NullString
	_ = db.QueryRowContext(ctx, `SELECT node_type, blob_id FROM nodes WHERE id = 'zf-mix'`).Scan(&nt, &bNull)
	if nt != "folder" || bNull.Valid {
		t.Fatalf("expected downgraded empty folder, got type=%s blob=%v", nt, bNull)
	}
}
