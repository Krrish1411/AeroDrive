package api

import (
	"context"
	"net/http"
	"sync"
)

// transferPauseGate coordinates mid-stream pause/resume for active uploads/downloads.
type transferPauseGate struct {
	mu           sync.Mutex
	globalPaused bool
	netOffline   bool
	pausedJobs   map[string]struct{}
	wakeCh       chan struct{}
}

func newTransferPauseGate() *transferPauseGate {
	return &transferPauseGate{
		pausedJobs: make(map[string]struct{}),
		wakeCh:     make(chan struct{}),
	}
}

func (g *transferPauseGate) notifyLocked() {
	close(g.wakeCh)
	g.wakeCh = make(chan struct{})
}

func (g *transferPauseGate) IsPaused(jobID string) bool {
	if g == nil {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.globalPaused {
		return true
	}
	_, ok := g.pausedJobs[jobID]
	return ok
}

func (g *transferPauseGate) PauseJob(jobID string) {
	if g == nil || jobID == "" {
		return
	}
	g.mu.Lock()
	g.pausedJobs[jobID] = struct{}{}
	g.mu.Unlock()
}

func (g *transferPauseGate) ResumeJob(jobID string) {
	if g == nil || jobID == "" {
		return
	}
	g.mu.Lock()
	delete(g.pausedJobs, jobID)
	g.notifyLocked()
	g.mu.Unlock()
}

func (g *transferPauseGate) ClearJob(jobID string) {
	if g == nil || jobID == "" {
		return
	}
	g.mu.Lock()
	delete(g.pausedJobs, jobID)
	g.mu.Unlock()
}

func (g *transferPauseGate) SetNetworkOffline(offline bool) {
	if g == nil {
		return
	}
	g.mu.Lock()
	was := g.netOffline
	g.netOffline = offline
	if was && !offline {
		g.notifyLocked()
	}
	g.mu.Unlock()
}

func (g *transferPauseGate) IsNetworkOffline() bool {
	if g == nil {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.netOffline
}

func (g *transferPauseGate) IsAllPaused() bool {
	if g == nil {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.globalPaused
}

func (g *transferPauseGate) SetGlobalPaused(paused bool) {
	if g == nil {
		return
	}
	g.mu.Lock()
	g.globalPaused = paused
	if !paused {
		g.notifyLocked()
	}
	g.mu.Unlock()
}

// WaitIfPaused blocks while globalPaused or jobID is paused, waking immediately on resume or ctx cancel.
func (g *transferPauseGate) WaitIfPaused(ctx context.Context, jobID string, onState func(paused bool)) error {
	if g == nil {
		return nil
	}
	entered := false
	for {
		g.mu.Lock()
		_, jobPaused := g.pausedJobs[jobID]
		paused := g.globalPaused || g.netOffline || jobPaused
		ch := g.wakeCh
		g.mu.Unlock()
		if !paused {
			if entered && onState != nil {
				onState(false)
			}
			return nil
		}
		if !entered {
			entered = true
			if onState != nil {
				onState(true)
			}
		}
		select {
		case <-ch:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (s *Server) pauseWaitFunc(ctx context.Context, jobID, name, drive, direction string, totalBytes int64) func() error {
	return func() error {
		return s.pauseGate.WaitIfPaused(ctx, jobID, func(paused bool) {
			if jobID == "" {
				return
			}
			status := "running"
			phase := "uploading"
			if direction == "download" {
				phase = "downloading"
			}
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
				"direction": direction, "bytes_total": totalBytes,
				"speed_bps": 0, "phase": phase, "status": status,
			})
		})
	}
}

func (s *Server) activeTransferDrive(jobID string) string {
	s.transfersMu.Lock()
	defer s.transfersMu.Unlock()
	if t, ok := s.activeTransfers[jobID]; ok && t.drive != "" {
		return t.drive
	}
	return ""
}

func (s *Server) handlePauseTransfer(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !s.isTransferActive(id) {
		writeError(w, http.StatusNotFound, "TRANSFER_NOT_FOUND", "Transfer is not active.")
		return
	}
	s.pauseGate.PauseJob(id)
	payload := map[string]any{"job_id": id, "status": "paused", "phase": "paused", "speed_bps": 0}
	if d := s.activeTransferDrive(id); d != "" {
		payload["drive"] = d
	}
	s.hub.Broadcast("transfer.progress", payload)
	writeJSON(w, http.StatusOK, map[string]any{"paused": true, "job_id": id})
}

func (s *Server) handleResumeTransfer(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !s.isTransferActive(id) {
		writeError(w, http.StatusNotFound, "TRANSFER_NOT_FOUND", "Transfer is not active.")
		return
	}
	s.pauseGate.ResumeJob(id)
	payload := map[string]any{"job_id": id, "status": "running"}
	if d := s.activeTransferDrive(id); d != "" {
		payload["drive"] = d
	}
	s.hub.Broadcast("transfer.progress", payload)
	writeJSON(w, http.StatusOK, map[string]any{"paused": false, "job_id": id})
}

func (s *Server) handleTransfersStatus(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"paused": s.pauseGate.IsAllPaused()})
}

func (s *Server) handlePauseAllTransfers(w http.ResponseWriter, _ *http.Request) {
	s.pauseGate.SetGlobalPaused(true)
	writeJSON(w, http.StatusOK, map[string]any{"global_paused": true})
}

func (s *Server) handleResumeAllTransfers(w http.ResponseWriter, _ *http.Request) {
	s.pauseGate.SetGlobalPaused(false)
	writeJSON(w, http.StatusOK, map[string]any{"global_paused": false})
}
