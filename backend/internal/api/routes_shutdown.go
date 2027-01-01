package api

import "net/http"

// SetShutdownTrigger registers the signal/context cancel func invoked by POST /api/v1/shutdown.
func (s *Server) SetShutdownTrigger(fn func()) {
	s.shutdownTrigger = fn
}

func (s *Server) handleShutdown(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"shutting_down": true})
	if fl, ok := w.(http.Flusher); ok {
		fl.Flush()
	}
	if s.shutdownTrigger != nil {
		go s.shutdownTrigger()
	}
}
