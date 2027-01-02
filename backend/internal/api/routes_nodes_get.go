package api

import (
	"errors"
	"log"
	"net/http"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func (s *Server) handleGetNode(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	drive := r.URL.Query().Get("drive")
	db, ok := s.resolveDriveDB(w, drive)
	if !ok {
		return
	}
	node, err := vfs.GetNode(r.Context(), db, id)
	if err != nil {
		if errors.Is(err, vfs.ErrNodeNotFound) {
			writeError(w, http.StatusNotFound, "NODE_NOT_FOUND", "Node not found.")
			return
		}
		log.Printf("api.nodes.get(%s): %v", drive, err)
		writeError(w, http.StatusInternalServerError, "GET_NODE_FAILED", "Failed to fetch node.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"node": node})
}
