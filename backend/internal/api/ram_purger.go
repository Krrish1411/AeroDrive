package api

import (
	"net/http"
	"runtime"
	"runtime/debug"
	"sync/atomic"
	"time"
)

type ramPurger struct {
	lastActivityUnixNano atomic.Int64
	lastPurgeUnixNano    atomic.Int64
	purgeFn              func()
}

func newRAMPurger(purgeFn func()) *ramPurger {
	p := &ramPurger{purgeFn: purgeFn}
	p.Touch()
	return p
}

func (p *ramPurger) Touch() {
	if p == nil {
		return
	}
	p.lastActivityUnixNano.Store(time.Now().UnixNano())
}

func (p *ramPurger) PurgeNow(force bool) {
	if p == nil {
		return
	}
	now := time.Now().UnixNano()
	prev := p.lastPurgeUnixNano.Load()
	// Rate-limit non-forced purges to at most once every 3 seconds.
	if !force && now-prev < int64(3*time.Second) {
		return
	}
	p.lastPurgeUnixNano.Store(now)
	if p.purgeFn != nil {
		p.purgeFn()
	}
	runtime.GC()
	debug.FreeOSMemory()
}

func (p *ramPurger) StartIdleLoop(stop <-chan struct{}) {
	if p == nil {
		return
	}
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			lastAct := p.lastActivityUnixNano.Load()
			idleFor := time.Since(time.Unix(0, lastAct))
			lastPurge := p.lastPurgeUnixNano.Load()
			if idleFor >= 10*time.Second && lastPurge < lastAct {
				p.PurgeNow(false)
			}
		}
	}
}

func (s *Server) handlePurgeRAM(w http.ResponseWriter, _ *http.Request) {
	s.ramPurger.PurgeNow(true)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
