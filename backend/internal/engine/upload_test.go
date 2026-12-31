package engine

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"context"
	"fmt"
	"io"
	"path/filepath"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

type memUploadItem struct {
	rel  string
	data []byte
}

func (m *memUploadItem) Name() string                 { return filepath.Base(m.rel) }
func (m *memUploadItem) RelPath() string              { return m.rel }
func (m *memUploadItem) Size() int64                  { return int64(len(m.data)) }
func (m *memUploadItem) Open() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(m.data)), nil }
func (m *memUploadItem) ClientThumbWebP() []byte      { return nil }

func TestResolveEffectiveModeAutoZip(t *testing.T) {
	mode, auto := ResolveEffectiveMode(20, UploadModeIndividual)
	if mode != UploadModeIndividual || auto {
		t.Fatalf("expected 20 files to stay individual, got mode=%s auto=%t", mode, auto)
	}
	mode, auto = ResolveEffectiveMode(21, UploadModeIndividual)
	if mode != UploadModeZipFolder || !auto {
		t.Fatalf("expected 21 files to auto-zip, got mode=%s auto=%t", mode, auto)
	}
}

func TestChooseZipMethod(t *testing.T) {
	if ChooseZipMethod("movie.mp4") != zip.Store || ChooseZipMethod("photo.JPG") != zip.Store {
		t.Fatalf("expected STORE for media files")
	}
	if ChooseZipMethod("notes.txt") != zip.Deflate || ChooseZipMethod("main.go") != zip.Deflate {
		t.Fatalf("expected DEFLATE for text/code files")
	}
}

func TestIndividualBLAKE3DedupStrict(t *testing.T) {
	ctx := context.Background()
	ndb, err := vfs.OpenNormalDB(ctx, filepath.Join(t.TempDir(), "dedup.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB failed: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	db := ndb.DB()

	payload := []byte("HELLO_AERODRIVE_DEDUP")
	hash, sz, err := ComputeBLAKE3Stream(bytes.NewReader(payload))
	if err != nil || sz != int64(len(payload)) {
		t.Fatalf("ComputeBLAKE3Stream failed: sz=%d err=%v", sz, err)
	}

	now := time.Now().Unix()
	_, err = db.ExecContext(ctx, `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, blake3_hash, ref_count, created_at)
VALUES ('B-IND', 'individual', 1001, 2, 10, ?, ?, 1, ?)`, sz, hash, now)
	if err != nil {
		t.Fatalf("insert blob failed: %v", err)
	}
	_, err = db.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at)
VALUES ('N-IND', ?, 'orig.txt', 'file', 'text/plain', 'doc', ?, 'B-IND', 0, ?, ?)`, vfs.NormalRootID, sz, now, now)
	if err != nil {
		t.Fatalf("insert live node failed: %v", err)
	}

	nodeID, hit, err := CheckAndLinkIndividualDedup(ctx, db, vfs.NormalRootID, "copy.txt", "text/plain", "doc", hash)
	if err != nil || !hit || nodeID == "" {
		t.Fatalf("expected dedup hit, got id=%s hit=%t err=%v", nodeID, hit, err)
	}

	var refCount int
	_ = db.QueryRowContext(ctx, `SELECT ref_count FROM blobs WHERE id = 'B-IND'`).Scan(&refCount)
	if refCount != 2 {
		t.Fatalf("expected ref_count=2 after dedup hit, got %d", refCount)
	}

	// Empty-file BLAKE3 must NEVER trigger dedup.
	emptyHash, _, _ := ComputeBLAKE3Stream(bytes.NewReader(nil))
	if _, eHit, eErr := CheckAndLinkIndividualDedup(ctx, db, vfs.NormalRootID, "empty.txt", "text/plain", "doc", emptyHash); eErr != nil || eHit {
		t.Fatalf("expected empty hash dedup rejected, got hit=%t err=%v", eHit, eErr)
	}

	// Zero message_id blob must NEVER trigger dedup.
	_, _ = db.ExecContext(ctx, `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, blake3_hash, ref_count, created_at)
VALUES ('B-ZERO', 'individual', 1001, 2, 0, 10, 'deadbeef', 1, ?)`, now)
	_, _ = db.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at)
VALUES ('N-ZERO', ?, 'zero.txt', 'file', 'text/plain', 'doc', 10, 'B-ZERO', 0, ?, ?)`, vfs.NormalRootID, now, now)
	if _, zHit, zErr := CheckAndLinkIndividualDedup(ctx, db, vfs.NormalRootID, "zero2.txt", "text/plain", "doc", "deadbeef"); zErr != nil || zHit {
		t.Fatalf("expected zero-message_id blob dedup rejected, got hit=%t err=%v", zHit, zErr)
	}
}

func TestStreamZipVolumes50FilesAcross4MBSplit(t *testing.T) {
	ctx := context.Background()
	const fileCount = 50
	const fileSize = 200 * 1024 // 50 * 200 KB = 10 MB -> ~3 volumes at 4 MB cap

	items := make([]UploadItem, 0, fileCount)
	originals := make(map[string][]byte, fileCount)
	for i := 0; i < fileCount; i++ {
		ext := ".jpg"
		if i%5 == 0 {
			ext = ".txt"
		}
		rel := fmt.Sprintf("folder/file_%02d%s", i, ext)
		data := bytes.Repeat([]byte{byte('A' + (i % 26))}, fileSize)
		items = append(items, &memUploadItem{rel: rel, data: data})
		originals[rel] = data
	}

	type volRecord struct {
		bytes   []byte
		entries []ZipEntryMeta
	}
	var volumes []volRecord

	err := StreamZipVolumes(ctx, items, 4*1024*1024, func(_ context.Context, _ int, r io.Reader, finalize func() ([]ZipEntryMeta, int64, error)) error {
		volBytes, err := io.ReadAll(r)
		if err != nil {
			return err
		}
		entries, total, err := finalize()
		if err != nil {
			return err
		}
		if int64(len(volBytes)) != total {
			return fmt.Errorf("volume byte count mismatch: read=%d counted=%d", len(volBytes), total)
		}
		volumes = append(volumes, volRecord{bytes: volBytes, entries: entries})
		return nil
	})
	if err != nil {
		t.Fatalf("StreamZipVolumes failed: %v", err)
	}
	if len(volumes) < 2 {
		t.Fatalf("expected >= 2 split volumes for 10 MB across 4 MB cap, got %d", len(volumes))
	}

	extracted := 0
	for vIdx, vol := range volumes {
		zr, err := zip.NewReader(bytes.NewReader(vol.bytes), int64(len(vol.bytes)))
		if err != nil {
			t.Fatalf("volume %d invalid zip: %v", vIdx, err)
		}
		if len(zr.File) != len(vol.entries) {
			t.Fatalf("volume %d file count mismatch: zip=%d meta=%d", vIdx, len(zr.File), len(vol.entries))
		}
		// Verify exact recorded byte-range extraction matches original 100%!
		for _, meta := range vol.entries {
			slice := vol.bytes[meta.DataOffset : meta.DataOffset+meta.CompSize]
			var got []byte
			if meta.Method == zip.Store {
				got = slice
			} else {
				fr := flate.NewReader(bytes.NewReader(slice))
				got, err = io.ReadAll(fr)
				_ = fr.Close()
				if err != nil {
					t.Fatalf("flate extract %s failed: %v", meta.RelPath, err)
				}
			}
			if !bytes.Equal(got, originals[meta.RelPath]) {
				t.Fatalf("byte-range extracted mismatch for %s (method=%d)", meta.RelPath, meta.Method)
			}
			extracted++
		}
	}
	if extracted != fileCount {
		t.Fatalf("expected %d extracted files, got %d", fileCount, extracted)
	}
}
