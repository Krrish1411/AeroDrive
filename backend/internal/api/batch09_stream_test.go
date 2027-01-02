package api

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

type failingDeflateReader struct {
	data   []byte
	read   bool
	err    error
	closed bool
}

func (f *failingDeflateReader) Read(p []byte) (int, error) {
	if f.read {
		return 0, f.err
	}
	f.read = true
	n := copy(p, f.data)
	return n, f.err
}

func (f *failingDeflateReader) Close() error {
	f.closed = true
	return nil
}

func TestReadDeflateChunkClosesOnMidStreamErrorAndEOF(t *testing.T) {
	// M3-H08: partial bytes + transient non-EOF error must close/nil stream and return the error.
	fr := &failingDeflateReader{data: bytes.Repeat([]byte("A"), 120), err: errors.New("telegram drop")}
	var s io.ReadCloser = fr
	chunk, err := readDeflateChunk(&s, 512)
	if err == nil {
		t.Fatal("M3-H08: expected non-nil error on mid-chunk read error with n > 0")
	}
	if chunk != nil {
		t.Fatalf("M3-H08: expected nil chunk on error, got len=%d", len(chunk))
	}
	if !fr.closed || s != nil {
		t.Fatalf("M3-H08: expected deflateStream closed and nil'd (closed=%v, s==nil=%v)", fr.closed, s == nil)
	}

	// M2-L07: final bytes + io.EOF must immediately close/nil stream while returning final bytes.
	for _, eofErr := range []error{io.EOF, io.ErrUnexpectedEOF} {
		er := &failingDeflateReader{data: []byte("tail"), err: eofErr}
		var es io.ReadCloser = er
		got, gErr := readDeflateChunk(&es, 512)
		if gErr != nil {
			t.Fatalf("M2-L07: unexpected err for %v: %v", eofErr, gErr)
		}
		if string(got) != "tail" {
			t.Fatalf("M2-L07: got %q, want %q", string(got), "tail")
		}
		if !er.closed || es != nil {
			t.Fatalf("M2-L07: expected stream closed and nil'd on %v (closed=%v, es==nil=%v)", eofErr, er.closed, es == nil)
		}
	}
}

func TestFormatContentDispositionAttachmentRFC6266(t *testing.T) {
	h1 := formatContentDispositionAttachment("cat😀.html")
	if strings.Contains(h1, `\U0001f600`) {
		t.Fatalf("M-M38: unexpected Go %%q escape in %q", h1)
	}
	if !strings.Contains(h1, `filename="cat_.html"`) || !strings.Contains(h1, `filename*=UTF-8''cat%F0%9F%98%80.html`) {
		t.Fatalf("M-M38: unexpected header for emoji html: %q", h1)
	}

	h2 := formatContentDispositionAttachment("a;b😀.zip")
	if !strings.Contains(h2, `filename="a_b_.zip"`) || !strings.Contains(h2, `filename*=UTF-8''a%3Bb%F0%9F%98%80.zip`) {
		t.Fatalf("M-M38: unexpected header for semicolon+emoji zip: %q", h2)
	}
}

func TestParseHTTPRangeMultiRangeAndPlusPrefix(t *testing.T) {
	// M3-M11: multi-range falls back to full content (200 OK).
	s, e, partial, err := parseHTTPRange("bytes=0-10,20-30", 100)
	if err != nil || partial || s != 0 || e != 99 {
		t.Fatalf("M3-M11: multi-range got (%d,%d,partial=%v,err=%v), want (0,99,false,nil)", s, e, partial, err)
	}

	// M3-M11: leading '+' signs must be rejected.
	for _, hdr := range []string{"bytes=+0-+10", "bytes=+0-10", "bytes=0-+10", "bytes=-+5"} {
		if _, _, _, rErr := parseHTTPRange(hdr, 100); rErr == nil {
			t.Fatalf("M3-M11: expected error for non-digit range %q", hdr)
		}
	}
}

func TestStreamETagAndIfRange(t *testing.T) {
	srv, ndb, _, _ := newBatch08TestServer(t)
	sqlDB := ndb.DB()
	data := []byte("0123456789abcdef")
	srv.blobFetcher = &packTestFetcher{data: data}
	now := time.Now().Unix()
	if _, err := sqlDB.Exec(`INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, blake3_hash, ref_count, created_at)
		VALUES ('blob-etag', 'individual', 1, 1, 1, ?, 'h-etag', 1, ?)`, len(data), now); err != nil {
		t.Fatalf("insert blob: %v", err)
	}
	if _, err := sqlDB.Exec(`INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, created_at, updated_at)
		VALUES ('n-etag', ?, 'sample.bin', 'file', 'application/octet-stream', 'other', ?, 'blob-etag', ?, ?)`, vfs.NormalRootID, len(data), now, now); err != nil {
		t.Fatalf("insert node: %v", err)
	}

	// HEAD to fetch ETag.
	headReq := httptest.NewRequest(http.MethodHead, "/api/v1/stream/normal/n-etag", nil)
	headReq.SetPathValue("drive", "normal")
	headReq.SetPathValue("nodeId", "n-etag")
	headRec := httptest.NewRecorder()
	srv.handleStreamNode(headRec, headReq)
	etag := headRec.Header().Get("ETag")
	if etag == "" || !strings.HasPrefix(etag, `"`) || !strings.HasSuffix(etag, `"`) {
		t.Fatalf("M2-M11: expected strong quoted ETag, got %q", etag)
	}

	// Matching strong If-Range -> 206.
	reqMatch := httptest.NewRequest(http.MethodGet, "/api/v1/stream/normal/n-etag", nil)
	reqMatch.SetPathValue("drive", "normal")
	reqMatch.SetPathValue("nodeId", "n-etag")
	reqMatch.Header.Set("Range", "bytes=0-3")
	reqMatch.Header.Set("If-Range", etag)
	recMatch := httptest.NewRecorder()
	srv.handleStreamNode(recMatch, reqMatch)
	if recMatch.Code != http.StatusPartialContent || recMatch.Body.String() != "0123" {
		t.Fatalf("M2-M11: matching If-Range got code=%d body=%q", recMatch.Code, recMatch.Body.String())
	}

	// Weak or mismatched If-Range -> 200 full body.
	for _, bad := range []string{`W/` + etag, `"deadbeef"`} {
		reqMiss := httptest.NewRequest(http.MethodGet, "/api/v1/stream/normal/n-etag", nil)
		reqMiss.SetPathValue("drive", "normal")
		reqMiss.SetPathValue("nodeId", "n-etag")
		reqMiss.Header.Set("Range", "bytes=0-3")
		reqMiss.Header.Set("If-Range", bad)
		recMiss := httptest.NewRecorder()
		srv.handleStreamNode(recMiss, reqMiss)
		if recMiss.Code != http.StatusOK || recMiss.Body.String() != string(data) {
			t.Fatalf("M2-M11: If-Range=%s got code=%d len=%d", bad, recMiss.Code, recMiss.Body.Len())
		}
	}
	_ = context.Background()
}

func TestStreamTicketDelimiterKindAndInlineTTL(t *testing.T) {
	now := time.Now()
	// M3-M59: length-prefixed framing prevents boundary shift between fields.
	t1, _ := IssueStreamTicketScoped("sec", "stream", "normal", "a|b", time.Minute, 0, now)
	t2, _ := IssueStreamTicketScoped("sec", "stream", "normal|a", "b", time.Minute, 0, now)
	if t1 == t2 {
		t.Fatal("M3-M59: length-prefixed MAC collided across shifted '|' boundary")
	}

	srv, _, _, _ := newBatch08TestServer(t)
	// Reject '|' and control char in node_id.
	for _, body := range []string{
		`{"drive":"normal","node_id":"bad|id"}`,
		`{"drive":"normal","node_id":"bad\nid"}`,
		`{"drive":"normal","node_id":"ok-id","kind":"unknown"}`,
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/stream/ticket", bytes.NewBufferString(body))
		rec := httptest.NewRecorder()
		srv.handleIssueStreamTicket(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("M3-M59: body=%s got %d, want 400", body, rec.Code)
		}
	}

	if inlineStreamTicketTTL > 2*time.Hour {
		t.Fatalf("M3-M59: expected inlineStreamTicketTTL <= 2h, got %v", inlineStreamTicketTTL)
	}
}
