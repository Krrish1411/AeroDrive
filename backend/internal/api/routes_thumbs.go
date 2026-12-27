package api

import (
	"bytes"
	"context"
	"database/sql"
	"log"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/engine"
	"github.com/krrish1411/aerodrive/backend/internal/thumbs"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

type thumbCall struct {
	done chan struct{}
	data []byte
	err  error
}

type cachedPack struct {
	data      []byte
	expiresAt time.Time
}

const (
	packCacheTTL     = 45 * time.Second
	maxPackCacheLen  = 4
	maxThumbPackRead = int64(1024 * 1024)
	thumbFetchTimeout = 12 * time.Second
	thumbNegTTL       = 10 * time.Minute
)

func maxThumbFallbackSourceSize() int64 {
	if runtime.GOOS == "android" {
		return 6 * 1024 * 1024
	}
	return 12 * 1024 * 1024
}

var (
	thumbFlightMu sync.Mutex
	thumbFlights  = make(map[string]*thumbCall)
	thumbNegCache = make(map[string]time.Time)
	thumbFetchSem = make(chan struct{}, 2)
	packCacheMu   sync.Mutex
	packCache     = make(map[string]cachedPack)
	packFlights   = make(map[string]*thumbCall)
)

func sniffThumbMIME(data []byte) string {
	if len(data) >= 2 && data[0] == 0xFF && data[1] == 0xD8 {
		return "image/jpeg"
	}
	if len(data) >= 4 && data[0] == 0x89 && data[1] == 0x50 && data[2] == 0x4E && data[3] == 0x47 {
		return "image/png"
	}
	return "image/webp"
}

func writeThumbResponse(w http.ResponseWriter, drive string, data []byte) {
	w.Header().Set("Content-Type", sniffThumbMIME(data))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if drive == "vault" {
		w.Header().Set("Cache-Control", "no-store, private")
	} else {
		w.Header().Set("Cache-Control", "private, max-age=86400")
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func fetchNormalPackCached(ctx context.Context, fetcher engine.BlobRangeFetcher, blobID string, minEnd int64) ([]byte, error) {
	now := time.Now()
	packCacheMu.Lock()
	if cp, ok := packCache[blobID]; ok && now.Before(cp.expiresAt) && int64(len(cp.data)) >= minEnd {
		packCacheMu.Unlock()
		return cp.data, nil
	}
	if existing, busy := packFlights[blobID]; busy {
		packCacheMu.Unlock()
		<-existing.done
		return existing.data, existing.err
	}
	call := &thumbCall{done: make(chan struct{})}
	packFlights[blobID] = call
	packCacheMu.Unlock()

	readLen := max(maxThumbPackRead, minEnd)
	data, err := fetcher.FetchBlobRange(ctx, blobID, 0, readLen)
	if err == nil && len(data) > 0 {
		packCacheMu.Lock()
		if len(packCache) >= maxPackCacheLen {
			for k := range packCache {
				delete(packCache, k)
				break
			}
		}
		packCache[blobID] = cachedPack{data: data, expiresAt: time.Now().Add(packCacheTTL)}
		packCacheMu.Unlock()
	}

	call.data = data
	call.err = err
	close(call.done)
	packCacheMu.Lock()
	delete(packFlights, blobID)
	packCacheMu.Unlock()
	return data, err
}

func (s *Server) handleGetThumb(w http.ResponseWriter, r *http.Request) {
	drive := r.PathValue("drive")
	nodeID := r.PathValue("nodeId")

	var masterKey []byte
	var err error
	if drive == "vault" {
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

	if s.thumbCache != nil {
		if cached, hit := s.thumbCache.Get(drive, nodeID); hit {
			writeThumbResponse(w, drive, cached)
			if drive == "vault" {
				clear(cached)
			}
			return
		}
	}

	if s.IsOffline() {
		writeError(w, http.StatusNotFound, "THUMB_NOT_CACHED_OFFLINE", "Thumbnail not cached offline.")
		return
	}

	var blobID sql.NullString
	var offset, size int64
	err = db.QueryRowContext(r.Context(), `
SELECT thumb_blob_id, thumb_offset, thumb_size FROM nodes WHERE id = ?`, nodeID).
		Scan(&blobID, &offset, &size)
	if err == nil && blobID.Valid && blobID.String != "" && size > 0 && s.blobFetcher != nil {
		var data []byte
		if drive == "vault" {
			data, err = crypto.DecryptRange(r.Context(), func(cCtx context.Context, cOff, cLen int64) ([]byte, error) {
				return s.blobFetcher.FetchBlobRange(cCtx, blobID.String, cOff, cLen)
			}, masterKey, offset, size)
		} else {
			packData, pErr := fetchNormalPackCached(r.Context(), s.blobFetcher, blobID.String, offset+size)
			if pErr == nil && int64(len(packData)) >= offset+size {
				data = make([]byte, size)
				copy(data, packData[offset:offset+size])
			} else {
				err = pErr
			}
		}
		if err == nil && len(data) > 0 {
			if s.thumbCache != nil {
				s.thumbCache.Put(drive, nodeID, data)
			}
			writeThumbResponse(w, drive, data)
			if drive == "vault" {
				clear(data)
			}
			return
		}
		log.Printf("aerodrive: thumb fetch failed (%s/%s blob=%s): %v — falling back to original image", drive, nodeID, blobID.String, err)
	}

	if s.blobFetcher == nil {
		writeError(w, http.StatusNotFound, "THUMB_FETCHER_UNAVAILABLE", "Blob fetcher not configured.")
		return
	}
	node, nErr := vfs.GetNode(r.Context(), db, nodeID)
	isImg := nErr == nil && (node.Category == "photo" || strings.HasPrefix(node.MimeType, "image/"))
	if !isImg || node.BlobID == nil || node.SizeBytes <= 0 || node.SizeBytes > maxThumbFallbackSourceSize() {
		writeError(w, http.StatusNotFound, "THUMB_NOT_FOUND", "Thumbnail not found.")
		return
	}

	key := drive + ":" + nodeID
	thumbFlightMu.Lock()
	if exp, neg := thumbNegCache[key]; neg {
		if time.Now().Before(exp) {
			thumbFlightMu.Unlock()
			writeError(w, http.StatusNotFound, "THUMB_NOT_FOUND", "Thumbnail unavailable.")
			return
		}
		delete(thumbNegCache, key)
	}
	if existing, busy := thumbFlights[key]; busy {
		thumbFlightMu.Unlock()
		<-existing.done
		if existing.err == nil && len(existing.data) > 0 {
			writeThumbResponse(w, drive, existing.data)
			return
		}
		writeError(w, http.StatusNotFound, "THUMB_NOT_FOUND", "Thumbnail not found.")
		return
	}
	call := &thumbCall{done: make(chan struct{})}
	thumbFlights[key] = call
	thumbFlightMu.Unlock()

	fetchCtx, cancel := context.WithTimeout(r.Context(), thumbFetchTimeout)
	defer cancel()
	select {
	case thumbFetchSem <- struct{}{}:
		defer func() { <-thumbFetchSem }()
	case <-fetchCtx.Done():
		call.err = fetchCtx.Err()
	}

	var buf []byte
	var off int64
	rem := node.SizeBytes
	for rem > 0 && call.err == nil {
		if fetchCtx.Err() != nil {
			call.err = fetchCtx.Err()
			break
		}
		cl := min(int64(engine.ChunkSize), rem)
		chunk, rErr := engine.ReadNodeRange(fetchCtx, node, s.blobFetcher, masterKey, off, cl)
		if rErr != nil || len(chunk) == 0 {
			call.err = rErr
			break
		}
		buf = append(buf, chunk...)
		if drive == "vault" {
			clear(chunk)
		}
		off += int64(len(chunk))
		rem -= int64(len(chunk))
	}

	if call.err == nil && len(buf) > 0 {
		thumbBytes, gErr := thumbs.GenerateThumbnailRAM(bytes.NewReader(buf))
		if gErr == nil && len(thumbBytes) > 0 {
			call.data = thumbBytes
			if drive == "normal" && s.thumbCache != nil {
				s.thumbCache.Put(drive, nodeID, call.data)
			}
		} else if len(buf) <= 2*1024*1024 {
			call.data = buf
		}
	}
	if drive == "vault" {
		clear(buf)
	}
	buf = nil
	close(call.done)
	thumbFlightMu.Lock()
	delete(thumbFlights, key)
	if call.err != nil || len(call.data) == 0 {
		thumbNegCache[key] = time.Now().Add(thumbNegTTL)
	}
	thumbFlightMu.Unlock()

	if call.err == nil && len(call.data) > 0 {
		writeThumbResponse(w, drive, call.data)
		if drive == "vault" {
			clear(call.data)
		}
		return
	}
	writeError(w, http.StatusNotFound, "THUMB_NOT_FOUND", "Thumbnail not found.")
}
