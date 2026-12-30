package api

import (
	"context"
	"net/http"
	"strings"
)

func (s *Server) attachStreamJob(r *http.Request) (context.Context, string, func()) {
	jobID := strings.TrimSpace(r.URL.Query().Get("job_id"))
	if jobID == "" {
		return r.Context(), "", func() {}
	}
	streamCtx, cancel := context.WithCancel(r.Context())
	s.registerTransferCancel(jobID, cancel)
	return streamCtx, jobID, func() {
		cancel()
		s.unregisterTransferCancel(jobID)
	}
}
