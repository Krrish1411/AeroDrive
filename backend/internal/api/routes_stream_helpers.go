package api

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func computeStreamETag(node vfs.Node) string {
	id := node.ID
	if node.BlobID != nil && *node.BlobID != "" {
		id = *node.BlobID
	}
	h := sha256.Sum256([]byte(fmt.Sprintf("%s:%d", id, node.SizeBytes)))
	return fmt.Sprintf(`"%x"`, h[:16])
}

func formatContentDispositionAttachment(rawName string) string {
	safe := strings.NewReplacer("\r", "", "\n", "").Replace(rawName)
	var ascii strings.Builder
	for _, r := range safe {
		switch {
		case r == '"' || r == '\\' || r == ';' || r < 0x20 || r > 0x7e:
			ascii.WriteByte('_')
		default:
			ascii.WriteRune(r)
		}
	}
	fallback := ascii.String()
	if fallback == "" {
		fallback = "download"
	}
	encoded := strings.ReplaceAll(url.PathEscape(safe), ";", "%3B")
	return fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, fallback, encoded)
}

func readDeflateChunk(stream *io.ReadCloser, maxLen int64) ([]byte, error) {
	if stream == nil || *stream == nil {
		return nil, io.EOF
	}
	buf := make([]byte, maxLen)
	n, rErr := io.ReadFull(*stream, buf)
	if rErr != nil {
		_ = (*stream).Close()
		*stream = nil
		if rErr == io.EOF || rErr == io.ErrUnexpectedEOF {
			if n > 0 {
				return buf[:n], nil
			}
			clear(buf)
			return nil, io.EOF
		}
		clear(buf)
		return nil, rErr
	}
	return buf[:n], nil
}

func isASCIIDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func writeStreamHeaders(w http.ResponseWriter, node vfs.Node, mime, drive string, totalLen, start, end int64, isPartial bool) {
	w.Header().Set("Content-Type", mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Content-Length", strconv.FormatInt(totalLen, 10))
	w.Header().Set("ETag", computeStreamETag(node))
	if node.UpdatedAt > 0 {
		w.Header().Set("Last-Modified", time.Unix(node.UpdatedAt, 0).UTC().Format(http.TimeFormat))
	}
	if drive == "vault" {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("Pragma", "no-cache")
	} else {
		w.Header().Set("Cache-Control", "private, max-age=30")
	}
	lowerMime := strings.ToLower(mime)
	lowerName := strings.ToLower(node.Name)
	if strings.Contains(lowerMime, "html") || strings.Contains(lowerMime, "svg") || strings.Contains(lowerMime, "javascript") || strings.Contains(lowerMime, "xml") ||
		lowerMime == "image/svg+xml" || lowerMime == "text/html" || lowerMime == "application/xhtml+xml" || lowerMime == "text/javascript" ||
		strings.HasSuffix(lowerName, ".html") || strings.HasSuffix(lowerName, ".htm") || strings.HasSuffix(lowerName, ".svg") || strings.HasSuffix(lowerName, ".xhtml") ||
		strings.HasSuffix(lowerName, ".xml") || strings.HasSuffix(lowerName, ".js") || strings.HasSuffix(lowerName, ".mjs") {
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
		w.Header().Set("Content-Disposition", formatContentDispositionAttachment(node.Name))
	}
	if isPartial {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, node.SizeBytes))
		w.WriteHeader(http.StatusPartialContent)
	} else {
		w.WriteHeader(http.StatusOK)
	}
}

func parseHTTPRange(header string, size int64) (start, end int64, partial bool, err error) {
	if header == "" || size == 0 {
		return 0, max(0, size-1), false, nil
	}
	if !strings.HasPrefix(header, "bytes=") {
		return 0, 0, false, errors.New("unsupported range unit")
	}
	spec := strings.TrimSpace(strings.TrimPrefix(header, "bytes="))
	if strings.Contains(spec, ",") {
		return 0, max(0, size-1), false, nil
	}
	parts := strings.SplitN(spec, "-", 2)
	if len(parts) != 2 {
		return 0, 0, false, errors.New("malformed range header")
	}
	if parts[0] == "" {
		if !isASCIIDigits(parts[1]) {
			return 0, 0, false, errors.New("invalid suffix range")
		}
		suffix, convErr := strconv.ParseInt(parts[1], 10, 64)
		if convErr != nil || suffix <= 0 {
			return 0, 0, false, errors.New("invalid suffix range")
		}
		if suffix > size {
			suffix = size
		}
		return size - suffix, size - 1, true, nil
	}
	if !isASCIIDigits(parts[0]) {
		return 0, 0, false, errors.New("range start out of bounds")
	}
	start, err = strconv.ParseInt(parts[0], 10, 64)
	if err != nil || start < 0 || start >= size {
		return 0, 0, false, errors.New("range start out of bounds")
	}
	if parts[1] == "" {
		end = start + min(size-1-start, maxOpenRangeBytes-1)
		return start, end, true, nil
	}
	if !isASCIIDigits(parts[1]) {
		return 0, 0, false, errors.New("invalid range end")
	}
	end, err = strconv.ParseInt(parts[1], 10, 64)
	if err != nil || end < start {
		return 0, 0, false, errors.New("invalid range end")
	}
	if end >= size {
		end = size - 1
	}
	return start, end, true, nil
}
