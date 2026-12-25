package api

import (
	"net/http"

	"github.com/krrish1411/aerodrive/backend/internal/engine"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func (s *Server) handleRepackCandidates(w http.ResponseWriter, r *http.Request) {
	drive := r.URL.Query().Get("drive")
	if drive == "" {
		drive = "normal"
	}
	db, ok := s.resolveDriveDB(w, drive)
	if !ok {
		return
	}

	s.cfgMu.RLock()
	threshold := s.cfg.RepackDeadThresholdPct
	s.cfgMu.RUnlock()

	candidates, err := engine.ListRepackCandidates(r.Context(), db, threshold)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "REPACK_LIST_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"drive":         drive,
		"threshold_pct": threshold,
		"candidates":    candidates,
	})
}

func (s *Server) handleRepackVolume(w http.ResponseWriter, r *http.Request) {
	blobID := r.PathValue("blobId")
	drive := r.URL.Query().Get("drive")
	if drive == "" {
		drive = "normal"
	}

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
	if s.blobFetcher == nil || s.commitVol == nil {
		writeError(w, http.StatusServiceUnavailable, "REPACK_NOT_CONFIGURED", "Volume repack fetcher/committer not configured.")
		return
	}

	res, err := engine.RepackVolume(r.Context(), db, blobID, s.blobFetcher, masterKey, s.commitVol)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "REPACK_FAILED", err.Error())
		return
	}
	if drive == "vault" {
		s.persistVaultIfUnlocked(r.Context())
	}
	if res.OldTelegramRef.MessageID > 0 {
		s.deleteTelegramBlobs(r.Context(), []vfs.TelegramBlobRef{res.OldTelegramRef})
	}
	s.markDriveDirty(drive)
	writeJSON(w, http.StatusOK, res)
}
