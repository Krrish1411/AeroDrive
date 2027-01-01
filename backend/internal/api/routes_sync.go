package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/krrish1411/aerodrive/backend/internal/syncer"
	"github.com/krrish1411/aerodrive/backend/internal/tg"
)

func (s *Server) handleListConflicts(w http.ResponseWriter, _ *http.Request) {
	if s.cloudSync == nil {
		writeJSON(w, http.StatusOK, map[string]any{"conflicts": []syncer.Conflict{}})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"conflicts": s.cloudSync.ListConflicts()})
}

func (s *Server) handleResolveConflict(w http.ResponseWriter, r *http.Request) {
	if s.cloudSync == nil {
		writeError(w, http.StatusServiceUnavailable, "SYNC_NOT_CONFIGURED", "Cloud sync is not configured.")
		return
	}
	id := r.PathValue("id")
	var body struct {
		Resolution string `json:"resolution"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid resolution payload.")
		return
	}
	if body.Resolution == "keep_remote" {
		body.Resolution = syncer.ResolutionKeepCloud
	}
	var targetConflict *syncer.Conflict
	for _, c := range s.cloudSync.ListConflicts() {
		if c.ID == id {
			cc := c
			targetConflict = &cc
			break
		}
	}
	if targetConflict != nil && targetConflict.Drive == "vault" {
		if body.Resolution == syncer.ResolutionKeepBoth {
			writeError(w, http.StatusBadRequest, "UNSUPPORTED_RESOLUTION", "Keep Both is not supported for encrypted Vault snapshot conflicts. Choose Keep Local or Keep Cloud.")
			return
		}
		if body.Resolution == syncer.ResolutionKeepCloud && s.vaultHolder != nil && s.vaultHolder.IsUnlocked() {
			writeError(w, http.StatusConflict, "VAULT_LOCK_REQUIRED", "Lock Vault before applying remote Vault snapshot.")
			return
		}
	}
	resolved, err := s.cloudSync.Resolve(id, body.Resolution)
	if err != nil {
		if errors.Is(err, syncer.ErrConflictNotFound) {
			writeError(w, http.StatusNotFound, "CONFLICT_NOT_FOUND", "Conflict not found.")
			return
		}
		writeError(w, http.StatusBadRequest, "INVALID_RESOLUTION", err.Error())
		return
	}
	if resolved.Drive == "vault" {
		if body.Resolution == syncer.ResolutionKeepLocal {
			if s.normalDB != nil && s.normalDB.DB() != nil {
				_, _ = s.normalDB.DB().ExecContext(r.Context(), `INSERT OR REPLACE INTO meta (key, value) VALUES ('restore_override_vault', '1')`)
			}
			go s.cloudSync.FlushNow("vault")
		} else if body.Resolution == syncer.ResolutionKeepCloud {
			if s.normalDB != nil && s.normalDB.DB() != nil {
				_, _ = s.normalDB.DB().ExecContext(r.Context(), `INSERT OR REPLACE INTO meta (key, value) VALUES ('dirty_vault', '0')`)
			}
			if s.syncPullFn != nil {
				_, _ = s.syncPullFn(tg.WithForcePull(r.Context()))
			}
		}
	} else if body.Resolution == syncer.ResolutionKeepLocal {
		s.markDriveDirty("normal")
		go s.cloudSync.FlushNow("normal")
	} else if body.Resolution == syncer.ResolutionKeepCloud {
		if s.normalDB != nil && s.normalDB.DB() != nil {
			_, _ = s.normalDB.DB().ExecContext(r.Context(), `INSERT OR REPLACE INTO meta (key, value) VALUES ('dirty_normal', '0')`)
		}
		if s.syncPullFn != nil {
			_, _ = s.syncPullFn(tg.WithForcePull(r.Context()))
		}
	} else if body.Resolution == syncer.ResolutionKeepBoth {
		// Preserve dirty_normal so pull performs an LWW merge keeping unsent local items, then push merged result.
		s.markDriveDirty("normal")
		if s.syncPullFn != nil {
			_, _ = s.syncPullFn(tg.WithForcePull(r.Context()))
		}
		go s.cloudSync.FlushNow("normal")
	}
	writeJSON(w, http.StatusOK, map[string]any{"conflict": resolved})
}

func (s *Server) handleSyncPush(w http.ResponseWriter, r *http.Request) {
	if s.cloudSync == nil {
		writeJSON(w, http.StatusOK, map[string]any{"status": "noop"})
		return
	}
	drive := r.URL.Query().Get("drive")
	if drive == "" {
		drive = "normal"
	}
	go s.cloudSync.FlushNow(drive)
	writeJSON(w, http.StatusAccepted, map[string]any{"status": "syncing", "drive": drive})
}

func (s *Server) handleSyncPull(w http.ResponseWriter, r *http.Request) {
	if s.syncPullFn == nil {
		writeJSON(w, http.StatusOK, map[string]any{"restored_nodes": 0, "skipped_reason": "not_configured"})
		return
	}
	res, err := s.syncPullFn(tg.WithForcePull(r.Context()))
	if err != nil {
		writeError(w, http.StatusBadGateway, "SYNC_PULL_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}
