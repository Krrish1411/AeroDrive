package api

import (
	"context"
	"runtime"
	"time"
)

// startRAMTelemetryTicker broadcasts heap usage every 1s only while at least
// one WebSocket client is connected (zero CPU/battery cost when idle).
func (s *Server) startRAMTelemetryTicker(ctx context.Context) {
	if s.hub == nil {
		return
	}
	go func() {
		ticker := time.NewTicker(1 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if s.hub.ClientCount() == 0 {
					continue
				}
				s.cfgMu.RLock()
				capMB := s.cfg.RAMCapMB
				s.cfgMu.RUnlock()
				if capMB <= 0 {
					capMB = 256
				}
				var m runtime.MemStats
				runtime.ReadMemStats(&m)
				s.hub.Broadcast("system.ram", map[string]any{
					"ram_used_bytes": int64(m.HeapAlloc),
					"ram_cap_mb":     capMB,
				})
			}
		}
	}()
}
