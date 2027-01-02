package api

import (
	"context"
	"net"
	"net/http"
	"sync"
	"time"
)

var (
	onlineVerifyInFlight sync.Map // map[*Server]bool

	connectivityProbeAddrs = []string{
		"149.154.167.50:443", // Telegram DC2
		"1.1.1.1:443",        // Cloudflare fallback
	}
)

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
	return !(s.pauseGate != nil && s.pauseGate.IsNetworkOffline()), s.IsOffline()
}

func (s *Server) runVerifyAndPullOnOnline(ctx context.Context) {
	if _, loaded := onlineVerifyInFlight.LoadOrStore(s, true); loaded {
		return
	}
	defer onlineVerifyInFlight.Delete(s)
	s.verifyAndPullOnOnline(ctx)
}

func (s *Server) probeAndUpdateNetwork() (wasOffline, online bool) {
	s.netCheckMu.Lock()
	defer s.netCheckMu.Unlock()
	wasOffline = s.pauseGate != nil && s.pauseGate.IsNetworkOffline()
	online = ProbeConnectivity(2 * time.Second)
	s.pauseGate.SetNetworkOffline(!online)
	return wasOffline, online
}

func (s *Server) handleNetCheck(w http.ResponseWriter, _ *http.Request) {
	wasOffline, online := s.probeAndUpdateNetwork()
	offlineMode := s.IsOffline()
	s.hub.Broadcast("network.status", map[string]any{
		"online":       online,
		"offline_mode": offlineMode,
	})
	if online && wasOffline {
		go s.runVerifyAndPullOnOnline(s.baseCtx)
	}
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
			prevOffline, online := s.probeAndUpdateNetwork()
			if forceBroadcast || prevOffline == online {
				s.hub.Broadcast("network.status", map[string]any{
					"online":       online,
					"offline_mode": s.IsOffline(),
				})
			}
			if (forceBroadcast && online) || (prevOffline && online) {
				go s.runVerifyAndPullOnOnline(ctx)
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

func (s *Server) verifyAndPullOnOnline(ctx context.Context) {
	if s.IsOffline() || s.channelMgr == nil {
		return
	}
	if s.startTGClient != nil {
		s.startTGClient(ctx)
	}
	tCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	activeID, _ := s.channelMgr.ActiveChannel(tCtx)
	if activeID <= 0 {
		return
	}
	exists, _, _, reason := s.channelMgr.VerifyActiveChannel(tCtx)
	if !exists && reason == "channel_missing" {
		if s.hub != nil {
			s.hub.Broadcast("storage.channel_missing", map[string]any{"reason": "Telegram storage channel was deleted or is no longer accessible."})
			s.hub.Broadcast("sync.status", map[string]any{"state": "error", "error": "Storage channel not found", "last_sync_at": 0})
		}
		if s.syncPullFn != nil {
			_, _ = s.syncPullFn(tCtx)
		}
		return
	}
	if exists {
		if s.syncPullFn != nil {
			if _, err := s.syncPullFn(tCtx); err != nil {
				return
			}
		}
		s.flushDirtyQueuesOnOnline(ctx)
	}
}

func (s *Server) flushDirtyQueuesOnOnline(ctx context.Context) {
	if s.cloudSync != nil && s.normalDB != nil && s.normalDB.DB() != nil {
		for _, drive := range []string{"normal", "vault"} {
			var dirty string
			if s.normalDB.DB().QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, "dirty_"+drive).Scan(&dirty) == nil && dirty == "1" {
				go s.cloudSync.FlushNow(drive)
			}
		}
	}
	pCtx, pCancel := context.WithTimeout(ctx, 30*time.Second)
	s.PurgeExpiredTrashAll(pCtx)
	pCancel()
	dCtx, dCancel := context.WithTimeout(ctx, 30*time.Second)
	s.DrainPendingTelegramDeletes(dCtx)
	dCancel()
}
