package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

type batch14BlobFetcher struct{}

func (batch14BlobFetcher) FetchBlobRange(_ context.Context, _ string, _ int64, _ int64) ([]byte, error) {
	return []byte("test"), nil
}

func TestHandleDownloadBatchZipSetsAcceptRangesNone(t *testing.T) {
	ctx := context.Background()
	ndb, err := vfs.OpenNormalDB(ctx, filepath.Join(t.TempDir(), "normal.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ndb.Close() }()
	if _, err := ndb.DB().ExecContext(ctx, `INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, ref_count, dead_bytes, is_encrypted, created_at) VALUES ('b1', 'individual', 1, 2, 10, 4, 1, 0, 0, 1000)`); err != nil {
		t.Fatal(err)
	}
	if _, err := ndb.DB().ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at) VALUES ('n1', 'root', 'a.txt', 'file', 'text/plain', 'doc', 4, 'b1', 0, 1000, 1000)`); err != nil {
		t.Fatal(err)
	}

	s := &Server{
		normalDB: ndb,
		tgDeps:   tgDeps{blobFetcher: batch14BlobFetcher{}},
		runtimeState: runtimeState{
			hub:       NewWSHub(),
			pauseGate: newTransferPauseGate(),
		},
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/transfers/download-batch-zip?drive=normal&ids=n1&name=out", nil)
	rr := httptest.NewRecorder()
	s.handleDownloadBatchZip(rr, req)
	if got := rr.Header().Get("Accept-Ranges"); got != "none" {
		t.Fatalf("expected Accept-Ranges: none on streaming ZIP, got %q (status=%d body=%q)", got, rr.Code, rr.Body.String())
	}
}
