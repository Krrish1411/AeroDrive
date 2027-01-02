package api

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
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
	var startEpoch uint64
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
		startEpoch = s.VaultEpoch()
		s.touchVaultActivity(drive)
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

	if node.SizeBytes == 0 && r.Header.Get("Range") != "" {
		w.Header().Set("Content-Range", "bytes */0")
		writeError(w, http.StatusRequestedRangeNotSatisfiable, "INVALID_RANGE", "range start out of bounds")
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
	isStoreZip := node.NodeType == "zip_entry" && uint16(node.ZipCompMethod) == zip.Store
	isDeflateZip := node.NodeType == "zip_entry" && uint16(node.ZipCompMethod) != zip.Store
	useCache := s.streamCache != nil && node.BlobID != nil && *node.BlobID != "" && (node.NodeType != "zip_entry" || isStoreZip)
	var deflateStream io.ReadCloser
	defer func() {
		if deflateStream != nil {
			_ = deflateStream.Close()
		}
	}()
	cacheKey := ""
	if node.BlobID != nil {
		cacheKey = *node.BlobID
		if isStoreZip {
			cacheKey = *node.BlobID + ":" + node.ID
		}
	}
	readAligned := func(ctx context.Context, logicalOff int64, maxLen int64) ([]byte, error) {
		if isDeflateZip && totalLen > 0 {
			if deflateStream == nil {
				ds, dErr := engine.OpenDeflateStream(ctx, node, s.blobFetcher, masterKey, logicalOff)
				if dErr != nil {
					return nil, dErr
				}
				deflateStream = ds
			}
			buf := make([]byte, maxLen)
			n, rErr := io.ReadFull(deflateStream, buf)
			if n > 0 {
				return buf[:n], nil
			}
			clear(buf)
			if deflateStream != nil {
				_ = deflateStream.Close()
				deflateStream = nil
			}
			if rErr == io.EOF || rErr == io.ErrUnexpectedEOF {
				return nil, io.EOF
			}
			return nil, rErr
		}
		if !useCache {
			return engine.ReadNodeRangeDB(ctx, db, node, s.blobFetcher, masterKey, logicalOff, maxLen)
		}
		alignedOff := (logicalOff / blockSz) * blockSz
		blockLen := min(blockSz, max(int64(0), node.SizeBytes-alignedOff))
		if blockLen <= 0 {
			return nil, nil
		}
		block, fErr := s.streamCache.GetOrFetch(ctx, cacheKey, alignedOff, isVault, func(fCtx context.Context) ([]byte, error) {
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
		if (readErr != nil || len(firstChunk) == 0) && !errors.Is(readErr, tg.ErrSessionExpired) && !errors.Is(readErr, crypto.ErrVaultLocked) && streamCtx.Err() == nil {
			select {
			case <-time.After(250 * time.Millisecond):
				if deflateStream != nil {
					_ = deflateStream.Close()
					deflateStream = nil
				}
				firstChunk, readErr = readAligned(streamCtx, start, firstLen)
			case <-streamCtx.Done():
				readErr = streamCtx.Err()
			}
		}
		if readErr != nil || len(firstChunk) == 0 {
			if errors.Is(readErr, crypto.ErrVaultLocked) {
				writeError(w, http.StatusLocked, "ERR_VAULT_LOCKED", "Vault is locked.")
				return
			}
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
				s.streamCache.PrefetchAsync(s.baseCtx, cacheKey, pOff, isVault, func(fCtx context.Context) ([]byte, error) {
					if isVault && (s.VaultEpoch() != startEpoch || s.vaultHolder == nil || !s.vaultHolder.IsUnlocked()) {
						return nil, crypto.ErrVaultLocked
					}
					return engine.ReadNodeRangeDB(fCtx, db, node, s.blobFetcher, prefKey, pOff, pLen)
				}, func() { clear(prefKey) })
			}
		}
	}

	var lastVaultTouch time.Time
	for remaining > 0 {
		if isVault && (s.VaultEpoch() != startEpoch || s.vaultHolder == nil || !s.vaultHolder.IsUnlocked()) {
			return
		}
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
	if body.Drive == "vault" && s.vaultHolder != nil && s.vaultHolder.IsUnlocked() {
		s.vaultHolder.Touch()
	}
	if body.PlaybackPosSec < 0 { body.PlaybackPosSec = 0 }
	db, ok := s.resolveDriveDB(w, body.Drive)
	if !ok { return }
	res, err := db.ExecContext(r.Context(), `UPDATE nodes SET playback_pos_sec = ? WHERE id = ?`, body.PlaybackPosSec, nodeID)
	if err != nil { writeError(w, http.StatusInternalServerError, "PLAYBACK_UPDATE_FAILED", err.Error()); return }
	if n, _ := res.RowsAffected(); n == 0 { writeError(w, http.StatusNotFound, "NODE_NOT_FOUND", "Node not found."); return }
	writeJSON(w, http.StatusOK, map[string]any{"saved": true, "playback_pos_sec": body.PlaybackPosSec})
}
