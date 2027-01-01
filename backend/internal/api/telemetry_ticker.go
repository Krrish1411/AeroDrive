package api

import (
	"context"
	"runtime"
	"time"
)

// startRAMTelemetryTicker broadcasts heap usage every 1s only while at least
// one WebSocket client is connected (zero CPU/battery cost when idle).
func (s *Server) startRAMTelemetryTicker(ctx context.Context, ramCapMB int) {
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
				var m runtime.MemStats
				runtime.ReadMemStats(&m)
				s.hub.Broadcast("system.ram", map[string]any{
					"ram_used_bytes": int64(m.HeapAlloc),
					"ram_cap_mb":     ramCapMB,
				})
			}
		}
	}()
}
