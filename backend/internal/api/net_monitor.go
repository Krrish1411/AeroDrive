package api

import (
	"context"
	"net"
	"net/http"
	"time"
)

var connectivityProbeAddrs = []string{
	"149.154.167.50:443", // Telegram DC2
	"1.1.1.1:443",        // Cloudflare fallback
}

// ProbeConnectivity performs a fast TCP dial check to detect live internet loss.
func ProbeConnectivity(timeout time.Duration) bool {
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	for _, addr := range connectivityProbeAddrs {
		conn, err := net.DialTimeout("tcp", addr, timeout)
		if err == nil {
			_ = conn.Close()
			return true
		}
	}
	return false
}

// CurrentNetworkStatus returns the current reachability and effective offline mode flags.
func (s *Server) CurrentNetworkStatus() (online bool, offlineMode bool) {
	return !s.netOffline.Load(), s.IsOffline()
}

func (s *Server) handleNetCheck(w http.ResponseWriter, _ *http.Request) {
	online := ProbeConnectivity(2 * time.Second)
	s.netOffline.Store(!online)
	s.pauseGate.SetNetworkOffline(!online)
	offlineMode := s.IsOffline()
	s.hub.Broadcast("network.status", map[string]any{
		"online":       online,
		"offline_mode": offlineMode,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"online":       online,
		"offline_mode": offlineMode,
	})
}

// StartNetMonitor runs a lightweight connectivity monitor every interval and
// broadcasts network.status WS events whenever reachability changes.
func (s *Server) StartNetMonitor(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 4 * time.Second
	}
	go func() {
		check := func(forceBroadcast bool) {
			online := ProbeConnectivity(2 * time.Second)
			prevOffline := s.netOffline.Swap(!online)
			s.pauseGate.SetNetworkOffline(!online)
			if forceBroadcast || prevOffline == online {
				s.hub.Broadcast("network.status", map[string]any{
					"online":       online,
					"offline_mode": s.IsOffline(),
				})
			}
		}
		check(true)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				check(false)
			}
		}
	}()
}
