package api

import (
	"encoding/json"
	"errors"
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

func (s *Server) handleMountEnable(w http.ResponseWriter, r *http.Request) {
	if s.mountMgr == nil {
		writeError(w, http.StatusNotImplemented, "ERR_MOUNT_UNAVAILABLE", "Native mount manager is not configured.")
		return
	}
	var req struct {
		MountPoint string `json:"mount_point"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	if err := s.mountMgr.Mount(req.MountPoint); err != nil {
		if errors.Is(err, mount.ErrUnsupportedPlatform) {
			writeError(w, http.StatusNotImplemented, "ERR_MOUNT_UNSUPPORTED_PLATFORM", err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, "ERR_MOUNT_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.mountMgr.Status())
}

func (s *Server) handleMountDisable(w http.ResponseWriter, _ *http.Request) {
	if s.mountMgr == nil {
		writeJSON(w, http.StatusOK, mount.Status{Available: false, Reason: "not_configured"})
		return
	}
	if err := s.mountMgr.Unmount(); err != nil {
		writeError(w, http.StatusInternalServerError, "ERR_UNMOUNT_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.mountMgr.Status())
}
