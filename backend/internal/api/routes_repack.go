package api

import (
	"net/http"

	"github.com/krrish1411/aerodrive/backend/internal/engine"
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
