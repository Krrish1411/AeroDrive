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

func (s *Server) streamPauseCallback(jobID, name, drive string, totalBytes int64) func(paused bool) {
	return func(paused bool) {
		if jobID == "" {
			return
		}
		status := "running"
		phase := "downloading"
		if paused {
			status = "paused"
			if s.pauseGate.IsNetworkOffline() {
				phase = "waiting_network"
			} else {
				phase = "paused"
			}
		}
		s.hub.Broadcast("transfer.progress", map[string]any{
			"job_id": jobID, "name": name, "drive": drive,
			"direction": "download", "bytes_total": totalBytes,
			"speed_bps": 0, "phase": phase, "status": status,
		})
	}
}

func (s *Server) waitStreamPause(ctx context.Context, jobID, name, drive string, totalBytes int64) error {
	if jobID == "" {
		return nil
	}
	return s.pauseGate.WaitIfPaused(ctx, jobID, s.streamPauseCallback(jobID, name, drive, totalBytes))
}

func (s *Server) waitForStreamNetwork(streamCtx context.Context, jobID, name, drive string, totalBytes int64) bool {
	if streamCtx.Err() != nil {
		return false
	}
	if s.IsOffline() || !ProbeConnectivity(1500*time.Millisecond) {
		s.pauseGate.SetNetworkOffline(true)
		waitCtx, waitCancel := context.WithTimeout(streamCtx, 10*time.Minute)
		wErr := s.pauseGate.WaitIfPaused(waitCtx, jobID, s.streamPauseCallback(jobID, name, drive, totalBytes))
		waitCancel()
		return wErr == nil
	}
	select {
	case <-time.After(1500 * time.Millisecond):
		return streamCtx.Err() == nil
	case <-streamCtx.Done():
		return false
	}
}

func (s *Server) readStreamChunkResilient(
	streamCtx context.Context,
	jobID, name, drive string,
	totalBytes int64,
	readFn func() ([]byte, error),
) ([]byte, error) {
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		chunk, err := readFn()
		if err == nil && len(chunk) > 0 {
			return chunk, nil
		}
		lastErr = err
		if !s.waitForStreamNetwork(streamCtx, jobID, name, drive, totalBytes) {
			break
		}
	}
	return nil, lastErr
}
