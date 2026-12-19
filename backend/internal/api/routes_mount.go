package api

import (
	"net/http"

	"github.com/krrish1411/aerodrive/backend/internal/mount"
)

func (s *Server) handleMountStatus(w http.ResponseWriter, _ *http.Request) {
	if s.mountMgr == nil {
		writeJSON(w, http.StatusOK, mount.Status{Available: false, Reason: "not_configured"})
		return
	}
	writeJSON(w, http.StatusOK, s.mountMgr.Status())
}
