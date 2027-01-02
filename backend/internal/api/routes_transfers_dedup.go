package api

import (
	"encoding/json"
	"net/http"

	"github.com/krrish1411/aerodrive/backend/internal/engine"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

// handleCheckDedup lets clients check BLAKE3 before uploading so duplicates link
// instantaneously with zero bytes sent to Telegram.
func (s *Server) handleCheckDedup(w http.ResponseWriter, r *http.Request) {
	if s.IsOffline() {
		writeError(w, http.StatusServiceUnavailable, "OFFLINE_READ_ONLY", "Offline mode is enabled. Changes are disabled while offline.")
		return
	}
	var body struct {
		Drive      string `json:"drive"`
		ParentID   string `json:"parent_id"`
		Name       string `json:"name"`
		MimeType   string `json:"mime_type"`
		SizeBytes  int64  `json:"size_bytes"`
		Blake3Hash string `json:"blake3_hash"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid request body.")
		return
	}
	if body.Drive == "" {
		body.Drive = "normal"
	}
	// Vault intentionally disables cross-file dedup to avoid leaking content equality.
	if body.Drive != "normal" {
		writeJSON(w, http.StatusOK, map[string]any{"deduped": false})
		return
	}
	db, ok := s.resolveDriveDB(w, body.Drive)
	if !ok {
		return
	}
	// Size-match fast-path: lets clients skip BLAKE3 hashing for unique file sizes.
	if body.Blake3Hash == "" {
		sizeMatch := false
		if body.SizeBytes > 0 {
			var found int
			if qErr := db.QueryRowContext(r.Context(), `
SELECT 1 FROM blobs
WHERE kind = 'individual' AND size_bytes = ? AND blake3_hash IS NOT NULL
  AND channel_id != 0 AND message_id > 0 AND size_bytes > 0 AND ref_count > 0
  AND EXISTS (SELECT 1 FROM nodes n WHERE n.blob_id = blobs.id AND n.is_trashed = 0)
LIMIT 1`,
				body.SizeBytes,
			).Scan(&found); qErr == nil && found == 1 {
				sizeMatch = true
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"deduped": false, "size_match": sizeMatch})
		return
	}
	parentID := body.ParentID
	if parentID == "" {
		parentID = vfs.NormalRootID
	}
	cleanName, sErr := vfs.SanitizeNodeName(body.Name)
	if sErr != nil {
		writeError(w, http.StatusBadRequest, "INVALID_NAME", sErr.Error())
		return
	}
	uniqueName, err := vfs.UniqueChildName(r.Context(), db, parentID, cleanName, false)
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_NAME", err.Error())
		return
	}
	mimeType := body.MimeType
	if mimeType == "" {
		mimeType = inferMimeType(uniqueName)
	}
	cat := inferCategory(uniqueName)
	nodeID, srcNodeID, hit, err := engine.CheckAndLinkIndividualDedupWithSource(
		r.Context(), db, parentID, uniqueName, mimeType, cat, body.Blake3Hash,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DEDUP_CHECK_FAILED", err.Error())
		return
	}
	if !hit {
		writeJSON(w, http.StatusOK, map[string]any{"deduped": false})
		return
	}
	if s.thumbCache != nil && srcNodeID != "" {
		if cached, ok := s.thumbCache.Get(body.Drive, srcNodeID); ok && len(cached) > 0 {
			s.thumbCache.Put(body.Drive, nodeID, cached)
		}
	}
	s.markDriveDirty(body.Drive)
	s.hub.Broadcast("drive.refresh", map[string]any{"drive": body.Drive})
	writeJSON(w, http.StatusCreated, map[string]any{
		"deduped": true,
		"node_id": nodeID,
		"name":    uniqueName,
	})
}
