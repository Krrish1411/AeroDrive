package api

import (
	"context"
	"database/sql"
	"net/http"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
)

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
			w.Header().Set("Content-Type", "image/webp")
			w.Header().Set("Cache-Control", "private, max-age=86400")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(cached)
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
	if err := db.QueryRowContext(r.Context(), `
SELECT thumb_blob_id, thumb_offset, thumb_size FROM nodes WHERE id = ?`, nodeID).
		Scan(&blobID, &offset, &size); err != nil || !blobID.Valid || blobID.String == "" || size <= 0 {
		writeError(w, http.StatusNotFound, "THUMB_NOT_FOUND", "Thumbnail not found.")
		return
	}
	if s.blobFetcher == nil {
		writeError(w, http.StatusNotFound, "THUMB_FETCHER_UNAVAILABLE", "Blob fetcher not configured.")
		return
	}

	var data []byte
	if drive == "vault" {
		data, err = crypto.DecryptRange(r.Context(), func(cCtx context.Context, cOff, cLen int64) ([]byte, error) {
			return s.blobFetcher.FetchBlobRange(cCtx, blobID.String, cOff, cLen)
		}, masterKey, offset, size)
	} else {
		data, err = s.blobFetcher.FetchBlobRange(r.Context(), blobID.String, offset, size)
	}
	if err != nil || len(data) == 0 {
		writeError(w, http.StatusNotFound, "THUMB_FETCH_FAILED", "Thumbnail could not be loaded.")
		return
	}

	if s.thumbCache != nil {
		s.thumbCache.Put(drive, nodeID, data)
	}

	w.Header().Set("Content-Type", "image/webp")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
	if drive == "vault" {
		clear(data)
	}
}
