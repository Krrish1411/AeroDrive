package api

import (
	"context"
	"database/sql"
	"log"
	"net/http"
	"strings"
	"sync"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/engine"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

type thumbCall struct {
	done chan struct{}
	data []byte
	err  error
}

var (
	thumbFlightMu sync.Mutex
	thumbFlights  = make(map[string]*thumbCall)
)

const maxCachedFallbackThumbBytes = int64(2 * 1024 * 1024)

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
			data, err = s.blobFetcher.FetchBlobRange(r.Context(), blobID.String, offset, size)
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

	// Fallback for uncached, legacy, or stale-pack photos (<= 10 MiB):
	// stream the image blob directly so thumbnails still appear.
	if s.blobFetcher == nil {
		writeError(w, http.StatusNotFound, "THUMB_FETCHER_UNAVAILABLE", "Blob fetcher not configured.")
		return
	}
	node, nErr := vfs.GetNode(r.Context(), db, nodeID)
	isImg := nErr == nil && (node.Category == "photo" || strings.HasPrefix(node.MimeType, "image/"))
	if !isImg || node.BlobID == nil || node.SizeBytes <= 0 || node.SizeBytes > 10*1024*1024 {
		writeError(w, http.StatusNotFound, "THUMB_NOT_FOUND", "Thumbnail not found.")
		return
	}
	if drive == "normal" && node.SizeBytes <= maxCachedFallbackThumbBytes {
		key := drive + ":" + nodeID
		thumbFlightMu.Lock()
		if existing, busy := thumbFlights[key]; busy {
			thumbFlightMu.Unlock()
			<-existing.done
			if existing.err == nil && len(existing.data) > 0 {
				writeThumbResponse(w, drive, existing.data)
				return
			}
		} else {
			call := &thumbCall{done: make(chan struct{})}
			thumbFlights[key] = call
			thumbFlightMu.Unlock()
			var buf []byte
			var off int64
			rem := node.SizeBytes
			for rem > 0 {
				cl := int64(engine.ChunkSize)
				if rem < cl {
					cl = rem
				}
				chunk, rErr := engine.ReadNodeRange(r.Context(), node, s.blobFetcher, masterKey, off, cl)
				if rErr != nil || len(chunk) == 0 {
					call.err = rErr
					break
				}
				buf = append(buf, chunk...)
				off += int64(len(chunk))
				rem -= int64(len(chunk))
			}
			if call.err == nil && len(buf) > 0 {
				call.data = buf
				if s.thumbCache != nil {
					s.thumbCache.Put(drive, nodeID, buf)
				}
			}
			close(call.done)
			thumbFlightMu.Lock()
			delete(thumbFlights, key)
			thumbFlightMu.Unlock()
			if call.err == nil && len(call.data) > 0 {
				writeThumbResponse(w, drive, call.data)
				return
			}
		}
	}

	mime := node.MimeType
	if mime == "" {
		mime = "image/jpeg"
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if drive == "vault" {
		w.Header().Set("Cache-Control", "no-store, private")
	} else {
		w.Header().Set("Cache-Control", "private, max-age=86400")
	}
	w.WriteHeader(http.StatusOK)
	remaining := node.SizeBytes
	var off int64
	for remaining > 0 {
		if r.Context().Err() != nil {
			return
		}
		chunkLen := int64(engine.ChunkSize)
		if remaining < chunkLen {
			chunkLen = remaining
		}
		chunk, readErr := engine.ReadNodeRange(r.Context(), node, s.blobFetcher, masterKey, off, chunkLen)
		if readErr != nil || len(chunk) == 0 {
			return
		}
		_, writeErr := w.Write(chunk)
		if drive == "vault" {
			clear(chunk)
		}
		if writeErr != nil {
			return
		}
		off += int64(len(chunk))
		remaining -= int64(len(chunk))
	}
}
