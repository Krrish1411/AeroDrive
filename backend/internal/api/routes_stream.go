package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/engine"
	"github.com/krrish1411/aerodrive/backend/internal/tg"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

const (
	streamBlockSize      = int64(512 * 1024)
	vaultStreamBlockSize = int64(7 * 64 * 1024) // 448 KB: 7 ADVC blocks fit inside one 512 KB TG chunk.
	maxOpenRangeBytes    = int64(1 * 1024 * 1024)
)

func (s *Server) handleStreamNode(w http.ResponseWriter, r *http.Request) {
	if s.blobFetcher == nil {
		writeError(w, http.StatusServiceUnavailable, "STREAM_NOT_CONFIGURED", "Blob range fetcher is not configured.")
		return
	}
	s.ramPurger.Touch()
	defer s.ramPurger.PurgeNow(false)
	drive, nodeID := r.PathValue("drive"), r.PathValue("nodeId")
	isVault := drive == "vault"
	var masterKey []byte
	var err error
	if isVault {
		if s.vaultKeyFn == nil {
			writeError(w, http.StatusLocked, "ERR_VAULT_LOCKED", "Vault is locked.")
			return
		}
		masterKey, err = s.vaultKeyFn()
		if err != nil {
			writeError(w, http.StatusLocked, "ERR_VAULT_LOCKED", "Vault is locked.")
			return
		}
		defer clear(masterKey)
	}
	db, ok := s.resolveDriveDB(w, drive)
	if !ok {
		return
	}
	streamCtx, jobID, releaseJob := s.attachStreamJob(r)
	defer releaseJob()
	node, err := vfs.GetNode(streamCtx, db, nodeID)
	if err != nil {
		if errors.Is(err, vfs.ErrNodeNotFound) {
			writeError(w, http.StatusNotFound, "NODE_NOT_FOUND", "Node not found.")
			return
		}
		writeError(w, http.StatusInternalServerError, "STREAM_NODE_FAILED", err.Error())
		return
	}

	start, end, isPartial, err := parseHTTPRange(r.Header.Get("Range"), node.SizeBytes)
	if err != nil {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", node.SizeBytes))
		writeError(w, http.StatusRequestedRangeNotSatisfiable, "INVALID_RANGE", err.Error())
		return
	}
	totalLen := end - start + 1
	if node.SizeBytes == 0 {
		totalLen = 0
	}
	mime := node.MimeType
	if mime == "" {
		mime = "application/octet-stream"
	}

	if r.Method == http.MethodHead {
		writeStreamHeaders(w, node, mime, drive, totalLen, start, end, isPartial)
		return
	}

	blockSz := streamBlockSize
	if isVault {
		blockSz = vaultStreamBlockSize
	}
	useCache := s.streamCache != nil && node.BlobID != nil && *node.BlobID != "" && node.NodeType != "zip_entry"
	readAligned := func(ctx context.Context, logicalOff int64, maxLen int64) ([]byte, error) {
		if !useCache {
			return engine.ReadNodeRangeDB(ctx, db, node, s.blobFetcher, masterKey, logicalOff, maxLen)
		}
		alignedOff := (logicalOff / blockSz) * blockSz
		blockLen := min(blockSz, max(int64(0), node.SizeBytes-alignedOff))
		if blockLen <= 0 {
			return nil, nil
		}
		block, fErr := s.streamCache.GetOrFetch(ctx, *node.BlobID, alignedOff, isVault, func(fCtx context.Context) ([]byte, error) {
			return engine.ReadNodeRangeDB(fCtx, db, node, s.blobFetcher, masterKey, alignedOff, blockLen)
		})
		if fErr != nil || len(block) == 0 {
			return block, fErr
		}
		sStart := logicalOff - alignedOff
		sEnd := min(int64(len(block)), sStart+maxLen)
		if sStart >= sEnd {
			return nil, nil
		}
		out := make([]byte, sEnd-sStart)
		copy(out, block[sStart:sEnd])
		return out, nil
	}

	var firstChunk []byte
	if totalLen > 0 {
		if s.waitStreamPause(streamCtx, jobID, node.Name, drive, totalLen) != nil {
			return
		}
		firstLen := min(totalLen, blockSz)
		var readErr error
		firstChunk, readErr = readAligned(streamCtx, start, firstLen)
		if (readErr != nil || len(firstChunk) == 0) && !errors.Is(readErr, tg.ErrSessionExpired) && streamCtx.Err() == nil {
			select {
			case <-time.After(250 * time.Millisecond):
				firstChunk, readErr = readAligned(streamCtx, start, firstLen)
			case <-streamCtx.Done():
				readErr = streamCtx.Err()
			}
		}
		if readErr != nil || len(firstChunk) == 0 {
			if errors.Is(readErr, tg.ErrSessionExpired) {
				writeError(w, http.StatusUnauthorized, "SESSION_EXPIRED", "Telegram session expired. Please sign in again.")
				return
			}
			msg := "empty response from Telegram"
			if readErr != nil {
				msg = readErr.Error()
			}
			log.Printf("aerodrive: stream %s/%s failed: %s", drive, nodeID, msg)
			writeError(w, http.StatusBadGateway, "STREAM_FETCH_FAILED", msg)
			return
		}
	}

	writeStreamHeaders(w, node, mime, drive, totalLen, start, end, isPartial)
	flusher, _ := w.(http.Flusher)
	offset := start
	remaining := totalLen
	if len(firstChunk) > 0 {
		_, writeErr := w.Write(firstChunk)
		n := int64(len(firstChunk))
		clear(firstChunk)
		if writeErr != nil {
			return
		}
		if flusher != nil {
			flusher.Flush()
		}
		offset += n
		remaining -= n
		if useCache && offset < node.SizeBytes {
			nextOff := (offset / blockSz) * blockSz
			for step := int64(0); step < 1; step++ {
				pOff := nextOff + step*blockSz
				if pOff >= node.SizeBytes {
					break
				}
				pLen := min(blockSz, node.SizeBytes-pOff)
				prefKey := append([]byte(nil), masterKey...)
				if !s.streamCache.PrefetchAsync(s.baseCtx, *node.BlobID, pOff, isVault, func(fCtx context.Context) ([]byte, error) {
					defer clear(prefKey)
					return engine.ReadNodeRangeDB(fCtx, db, node, s.blobFetcher, prefKey, pOff, pLen)
				}) {
					clear(prefKey)
				}
			}
		}
	}

	var lastVaultTouch time.Time
	for remaining > 0 {
		if s.waitStreamPause(streamCtx, jobID, node.Name, drive, totalLen) != nil || streamCtx.Err() != nil {
			return
		}
		if isVault && s.vaultHolder != nil && time.Since(lastVaultTouch) >= 10*time.Second {
			lastVaultTouch = time.Now()
			s.vaultHolder.Touch()
		}
		chunkLen := min(remaining, blockSz)
		chunk, readErr := s.readStreamChunkResilient(streamCtx, jobID, node.Name, drive, totalLen, func() ([]byte, error) {
			return readAligned(streamCtx, offset, chunkLen)
		})
		if readErr != nil || len(chunk) == 0 {
			return
		}
		_, writeErr := w.Write(chunk)
		n := int64(len(chunk))
		clear(chunk)
		if writeErr != nil {
			return
		}
		if flusher != nil {
			flusher.Flush()
		}
		offset += n
		remaining -= n
	}
}

func writeStreamHeaders(w http.ResponseWriter, node vfs.Node, mime, drive string, totalLen, start, end int64, isPartial bool) {
	w.Header().Set("Content-Type", mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Content-Length", strconv.FormatInt(totalLen, 10))
	if drive == "vault" {
		w.Header().Set("Cache-Control", "no-store, private")
		w.Header().Set("Pragma", "no-cache")
	} else {
		w.Header().Set("Cache-Control", "private, max-age=300")
	}
	lowerMime := strings.ToLower(mime)
	lowerName := strings.ToLower(node.Name)
	if strings.Contains(lowerMime, "html") || strings.Contains(lowerMime, "svg") || strings.Contains(lowerMime, "javascript") || strings.Contains(lowerMime, "xml") ||
		strings.HasSuffix(lowerName, ".html") || strings.HasSuffix(lowerName, ".htm") || strings.HasSuffix(lowerName, ".svg") || strings.HasSuffix(lowerName, ".xhtml") {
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

func (s *Server) handleUpdatePlayback(w http.ResponseWriter, r *http.Request) {
	nodeID := r.PathValue("id")
	var body struct {
		Drive          string `json:"drive"`
		PlaybackPosSec int64  `json:"playback_pos_sec"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid playback payload.")
		return
	}
	if body.PlaybackPosSec < 0 { body.PlaybackPosSec = 0 }
	db, ok := s.resolveDriveDB(w, body.Drive)
	if !ok { return }
	res, err := db.ExecContext(r.Context(), `UPDATE nodes SET playback_pos_sec = ? WHERE id = ?`, body.PlaybackPosSec, nodeID)
	if err != nil { writeError(w, http.StatusInternalServerError, "PLAYBACK_UPDATE_FAILED", err.Error()); return }
	if n, _ := res.RowsAffected(); n == 0 { writeError(w, http.StatusNotFound, "NODE_NOT_FOUND", "Node not found."); return }
	writeJSON(w, http.StatusOK, map[string]any{"saved": true, "playback_pos_sec": body.PlaybackPosSec})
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
