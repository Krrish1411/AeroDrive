package api

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func writeStreamHeaders(w http.ResponseWriter, node vfs.Node, mime, drive string, totalLen, start, end int64, isPartial bool) {
	w.Header().Set("Content-Type", mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Content-Length", strconv.FormatInt(totalLen, 10))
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
		safeDL := strings.NewReplacer(`"`, "_", "\n", "", "\r", "").Replace(node.Name)
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", safeDL))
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
		return 0, 0, false, errors.New("multi-range not supported")
	}
	parts := strings.SplitN(spec, "-", 2)
	if len(parts) != 2 {
		return 0, 0, false, errors.New("malformed range header")
	}
	if parts[0] == "" {
		suffix, convErr := strconv.ParseInt(parts[1], 10, 64)
		if convErr != nil || suffix <= 0 {
			return 0, 0, false, errors.New("invalid suffix range")
		}
		if suffix > size {
			suffix = size
		}
		return size - suffix, size - 1, true, nil
	}
	start, err = strconv.ParseInt(parts[0], 10, 64)
	if err != nil || start < 0 || start >= size {
		return 0, 0, false, errors.New("range start out of bounds")
	}
	if parts[1] == "" {
		end = min(size-1, start+maxOpenRangeBytes-1)
		return start, end, true, nil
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
