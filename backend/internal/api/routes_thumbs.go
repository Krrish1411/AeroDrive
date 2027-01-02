package api

import (
	"context"
	"database/sql"
	"log"
	"net/http"
	"runtime"
	"runtime/debug"
	"sync"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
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
			startEpoch := s.VaultEpoch()
			data, err = crypto.DecryptRange(r.Context(), func(cCtx context.Context, cOff, cLen int64) ([]byte, error) {
				return s.blobFetcher.FetchBlobRange(cCtx, blobID.String, cOff, cLen)
			}, masterKey, offset, size)
			if s.VaultEpoch() != startEpoch || s.vaultHolder == nil || !s.vaultHolder.IsUnlocked() {
				clear(data)
				writeError(w, http.StatusLocked, "ERR_VAULT_LOCKED", "Vault was locked.")
				return
			}
		} else {
			if offset < 0 || size < 0 || size > maxAllowedPackRead || offset > maxAllowedPackRead-size {
				err = sql.ErrNoRows
			} else {
				packData, pErr := fetchNormalPackCached(r.Context(), s.blobFetcher, blobID.String, offset+size, s.packCacheLimitBytes())
				total := int64(len(packData))
				if pErr == nil && offset <= total && size <= total-offset {
					data = make([]byte, size)
					copy(data, packData[offset:offset+size])
				} else {
					err = pErr
				}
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
		log.Printf("aerodrive: thumb fetch failed (%s/%s blob=%s): %v — falling back to original media", drive, nodeID, blobID.String, err)
	}

	s.serveThumbFallback(w, r, db, drive, nodeID, contentKey, blobID, masterKey)
}

func (s *Server) handleClearThumbCache(w http.ResponseWriter, _ *http.Request) {
	var freed int64
	if s.thumbCache != nil {
		freed = s.thumbCache.ClearDisk()
	}
	ClearThumbNegCache()
	purgeAllPackCache()
	writeJSON(w, http.StatusOK, map[string]any{
		"cleared":                true,
		"freed_bytes":            freed,
		"local_cache_used_bytes": int64(0),
	})
}
