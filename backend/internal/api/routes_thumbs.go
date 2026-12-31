package api

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"os"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/engine"
	"github.com/krrish1411/aerodrive/backend/internal/thumbs"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

var (
	lastThumbGCMu sync.Mutex
	lastThumbGC   time.Time
)

func triggerLargeThumbGC() {
	lastThumbGCMu.Lock()
	if time.Since(lastThumbGC) < 3*time.Second {
		lastThumbGCMu.Unlock()
		return
	}
	lastThumbGC = time.Now()
	lastThumbGCMu.Unlock()
	go func() {
		runtime.GC()
		debug.FreeOSMemory()
	}()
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

	var blobID, nodeBlobID, blake3Hash, nodeType sql.NullString
	var offset, size int64
	err = db.QueryRowContext(r.Context(), `
SELECT n.thumb_blob_id, n.thumb_offset, n.thumb_size, n.blob_id, b.blake3_hash, n.node_type
FROM nodes n LEFT JOIN blobs b ON b.id = n.blob_id WHERE n.id = ?`, nodeID).
		Scan(&blobID, &offset, &size, &nodeBlobID, &blake3Hash, &nodeType)
	isZipEntry := nodeType.String == "zip_entry"
	contentKey := ""
	if !isZipEntry {
		contentKey = normalThumbContentKey(drive, blake3Hash.String, nodeBlobID.String)
	}
	if drive == "normal" && contentKey != "" && s.thumbCache != nil {
		if cached, _, hit := s.thumbCache.GetByKey(contentKey); hit {
			writeThumbResponse(w, drive, cached)
			return
		}
	}

	if s.IsOffline() {
		writeError(w, http.StatusNotFound, "THUMB_NOT_CACHED_OFFLINE", "Thumbnail not cached offline.")
		return
	}
	if !isZipEntry && (!blobID.Valid || blobID.String == "" || size <= 0) && nodeBlobID.Valid && nodeBlobID.String != "" {
		_ = db.QueryRowContext(r.Context(), `
SELECT thumb_blob_id, thumb_offset, thumb_size FROM nodes
WHERE blob_id = ? AND node_type != 'zip_entry' AND thumb_blob_id IS NOT NULL AND thumb_size > 0 LIMIT 1`, nodeBlobID.String).
			Scan(&blobID, &offset, &size)
	}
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
				if contentKey != "" {
					s.thumbCache.PutByKey(contentKey, data, sniffThumbMIME(data))
				} else {
					s.thumbCache.Put(drive, nodeID, data)
				}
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
	isPdf := nErr == nil && (node.MimeType == "application/pdf" || strings.HasSuffix(strings.ToLower(node.Name), ".pdf"))
	if (!isImg && !isPdf) || node.BlobID == nil || node.SizeBytes <= 0 || node.SizeBytes > maxThumbFallbackSourceSize() {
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

	queueCtx, queueCancel := context.WithTimeout(r.Context(), thumbQueueTimeout)
	select {
	case thumbFetchSem <- struct{}{}:
		defer func() { <-thumbFetchSem }()
	case <-queueCtx.Done():
		call.err = queueCtx.Err()
	}
	queueCancel()
	fetchCtx, cancel := context.WithTimeout(r.Context(), thumbFetchTimeout)
	defer cancel()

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
		var thumbBytes []byte
		var gErr error
		if isPdf {
			if tf, fErr := os.CreateTemp("", "ad-pdf-fb-*.pdf"); fErr == nil {
				tmpPath := tf.Name()
				_ = os.Chmod(tmpPath, 0o600)
				_, wErr := tf.Write(buf)
				_ = tf.Close()
				if wErr == nil {
					thumbBytes, gErr = thumbs.ExtractPdfThumbPdftoppm(fetchCtx, tmpPath)
				} else {
					gErr = wErr
				}
				_ = os.Remove(tmpPath)
			} else {
				gErr = fErr
			}
		} else {
			thumbBytes, gErr = thumbs.GenerateThumbnailRAM(bytes.NewReader(buf))
		}
		if gErr == nil && len(thumbBytes) > 0 {
			call.data = thumbBytes
			if drive == "normal" && s.thumbCache != nil {
				if contentKey != "" {
					s.thumbCache.PutByKey(contentKey, call.data, sniffThumbMIME(call.data))
				} else {
					s.thumbCache.Put(drive, nodeID, call.data)
				}
			}
			if drive == "normal" && s.thumbSync != nil && (!blobID.Valid || blobID.String == "") {
				go s.thumbSync(s.baseCtx, drive, nodeID, append([]byte(nil), call.data...))
			}
		} else if !isPdf && len(buf) <= 2*1024*1024 {
			call.data = buf
		}
	}
	largeSrc := len(buf) > 4*1024*1024
	if drive == "vault" {
		clear(buf)
	}
	buf = nil
	if largeSrc {
		triggerLargeThumbGC()
	}
	close(call.done)
	thumbFlightMu.Lock()
	delete(thumbFlights, key)
	if call.err == nil && len(call.data) == 0 && !s.IsOffline() {
		thumbNegCache[key] = time.Now().Add(thumbNegTTL)
	} else if call.err != nil && !errors.Is(call.err, context.Canceled) && !errors.Is(call.err, context.DeadlineExceeded) && !s.IsOffline() {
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

func (s *Server) handleClearThumbCache(w http.ResponseWriter, _ *http.Request) {
	var freed int64
	if s.thumbCache != nil {
		freed = s.thumbCache.ClearDisk()
	}
	ClearThumbNegCache()
	writeJSON(w, http.StatusOK, map[string]any{
		"cleared":                true,
		"freed_bytes":            freed,
		"local_cache_used_bytes": int64(0),
	})
}
