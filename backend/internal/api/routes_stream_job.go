package api

import (
	"context"
	"net/http"
	"strings"
	"time"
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

func (s *Server) waitForStreamNetwork(streamCtx context.Context, jobID string) bool {
	if streamCtx.Err() != nil || (!s.IsOffline() && ProbeConnectivity(1500*time.Millisecond)) {
		return false
	}
	s.pauseGate.SetNetworkOffline(true)
	waitCtx, waitCancel := context.WithTimeout(streamCtx, 10*time.Minute)
	wErr := s.pauseGate.WaitIfPaused(waitCtx, jobID, nil)
	waitCancel()
	return wErr == nil
}
