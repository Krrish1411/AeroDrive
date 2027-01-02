package tg

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/config"
)

var (
	ErrNoHealthyWorker = errors.New("ERR_NO_HEALTHY_WORKER")
	ErrWorkerNotFound  = errors.New("ERR_WORKER_NOT_FOUND")
)

// Worker represents a single MTProto transfer session (User or Bot).
type Worker struct {
	ID        string
	Label     string
	IsBot     bool
	Enabled   bool
	Degraded  bool
	Connected bool
	Client    *BotMTProtoClient
	inFlight  atomic.Int64
	mu        sync.RWMutex
}

// InFlight returns the number of active chunk operations on this worker.
func (w *Worker) InFlight() int64 {
	return w.inFlight.Load()
}

// SetDegraded updates the worker's degraded flag (e.g. bot kicked from group).
func (w *Worker) SetDegraded(degraded bool) {
	w.mu.Lock()
	w.Degraded = degraded
	w.mu.Unlock()
}

func (w *Worker) isUsable() bool {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.Enabled && !w.Degraded && w.Connected
}

// WorkerPool routes chunks across the User Worker and up to 10 Bot Workers,
// skipping any worker currently cooling down in WorkerLimiter.
type WorkerPool struct {
	mu      sync.RWMutex
	mode    config.TransferMode
	limiter *WorkerLimiter
	workers map[string]*Worker
	order   []string
}

// NewWorkerPool constructs a WorkerPool for the specified transfer mode.
func NewWorkerPool(mode config.TransferMode, limiter *WorkerLimiter) *WorkerPool {
	if mode == "" {
		mode = config.ModeSingleUser
	}
	if limiter == nil {
		limiter = NewWorkerLimiter(nil)
	}
	return &WorkerPool{
		mode:    mode,
		limiter: limiter,
		workers: make(map[string]*Worker),
	}
}

// SetMode updates the pool routing mode (single_user or hybrid_bot).
func (p *WorkerPool) SetMode(mode config.TransferMode) {
	p.mu.Lock()
	p.mode = mode
	p.mu.Unlock()
}

// Register adds or updates a worker in the pool.
func (p *WorkerPool) Register(w *Worker) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, exists := p.workers[w.ID]; !exists {
		p.order = append(p.order, w.ID)
	}
	p.workers[w.ID] = w
}

// DrainAndClearBots removes all bot workers from the pool under lock, waits until active chunks finish
// (or ctx expires), then closes them while preserving non-bot workers.
func (p *WorkerPool) DrainAndClearBots(ctx context.Context) {
	p.mu.Lock()
	var bots []*Worker
	kept := make([]string, 0, len(p.order))
	for _, id := range p.order {
		w := p.workers[id]
		if w != nil && w.IsBot {
			bots = append(bots, w)
			delete(p.workers, id)
			continue
		}
		kept = append(kept, id)
	}
	p.order = kept
	p.mu.Unlock()
	for _, w := range bots {
		w.mu.Lock()
		w.Enabled = false
		w.mu.Unlock()
	}
	if len(bots) > 0 && ctx != nil {
		for {
			active := false
			for _, w := range bots {
				if w.inFlight.Load() > 0 {
					active = true
					break
				}
			}
			if !active {
				break
			}
			select {
			case <-ctx.Done():
				goto closeNow
			case <-time.After(10 * time.Millisecond):
			}
		}
	}
closeNow:
	for _, w := range bots {
		if w.Client != nil {
			w.Client.Close()
		}
	}
}

// ClearBots removes and closes all bot workers from the pool while keeping non-bot workers.
func (p *WorkerPool) ClearBots() {
	p.mu.Lock()
	var toClose []*BotMTProtoClient
	kept := make([]string, 0, len(p.order))
	for _, id := range p.order {
		w := p.workers[id]
		if w != nil && w.IsBot {
			if w.Client != nil {
				toClose = append(toClose, w.Client)
			}
			delete(p.workers, id)
			continue
		}
		kept = append(kept, id)
	}
	p.order = kept
	p.mu.Unlock()
	for _, c := range toClose {
		c.Close()
	}
}

// IsDegraded reports whether the named worker is currently marked degraded in the pool.
func (p *WorkerPool) IsDegraded(id string) bool {
	p.mu.RLock()
	w := p.workers[id]
	p.mu.RUnlock()
	if w == nil {
		return false
	}
	w.mu.RLock()
	deg := w.Degraded
	w.mu.RUnlock()
	return deg
}

// MarkDegraded toggles the degraded state on the named worker.
func (p *WorkerPool) MarkDegraded(id string, degraded bool) {
	p.mu.RLock()
	w := p.workers[id]
	p.mu.RUnlock()
	if w != nil {
		w.SetDegraded(degraded)
	}
}

// RemoveWorker removes the worker under lock, drains in-flight chunks until ctx expires, and closes its client.
func (p *WorkerPool) RemoveWorker(ctx context.Context, id string) error {
	p.mu.Lock()
	w, ok := p.workers[id]
	if !ok {
		p.mu.Unlock()
		return fmt.Errorf("tg.pool.remove: %w", ErrWorkerNotFound)
	}
	delete(p.workers, id)
	nextOrder := make([]string, 0, len(p.order))
	for _, wid := range p.order {
		if wid != id {
			nextOrder = append(nextOrder, wid)
		}
	}
	p.order = nextOrder
	p.mu.Unlock()

	w.mu.Lock()
	w.Enabled = false
	w.mu.Unlock()

	var drainErr error
	for w.inFlight.Load() > 0 {
		select {
		case <-ctx.Done():
			drainErr = fmt.Errorf("tg.pool.remove: drain timeout: %w", ctx.Err())
			goto closeWorker
		case <-time.After(10 * time.Millisecond):
		}
	}

closeWorker:
	if w.Client != nil {
		w.Client.Close()
	}
	return drainErr
}

// PickWorker selects the least-in-flight healthy worker (bot in hybrid mode, user fallback).
func (p *WorkerPool) PickWorker() (*Worker, func(), error) {
	return p.pick()
}

// PickUploadWorker selects the least-in-flight healthy worker for uploads.
func (p *WorkerPool) PickUploadWorker() (*Worker, func(), error) {
	return p.pick()
}

// PickDownloadWorker selects the least-in-flight healthy worker for downloads.
func (p *WorkerPool) PickDownloadWorker() (*Worker, func(), error) {
	return p.pick()
}

func (p *WorkerPool) pick() (*Worker, func(), error) {
	for attempt := 0; attempt < 3; attempt++ {
		p.mu.RLock()
		mode := p.mode
		snapshot := make([]*Worker, 0, len(p.order))
		for _, id := range p.order {
			snapshot = append(snapshot, p.workers[id])
		}
		var chosen *Worker
		if mode == config.ModeHybridBot {
			chosen = selectLeastInFlight(snapshot, true, p.limiter)
		}
		if chosen == nil {
			chosen = selectLeastInFlight(snapshot, false, p.limiter)
		}
		if chosen == nil {
			p.mu.RUnlock()
			return nil, func() {}, ErrNoHealthyWorker
		}
		chosen.inFlight.Add(1)
		stillUsable := chosen.isUsable()
		p.mu.RUnlock()
		if !stillUsable {
			chosen.inFlight.Add(-1)
			continue
		}
		var once sync.Once
		release := func() {
			once.Do(func() {
				chosen.inFlight.Add(-1)
			})
		}
		return chosen, release, nil
	}
	return nil, func() {}, ErrNoHealthyWorker
}

func selectLeastInFlight(workers []*Worker, botsOnly bool, limiter *WorkerLimiter) *Worker {
	var best *Worker
	var bestLoad int64
	for _, w := range workers {
		if botsOnly != w.IsBot {
			continue
		}
		if !w.isUsable() {
			continue
		}
		if limiter != nil && limiter.IsBlocked(w.ID) {
			continue
		}
		load := w.inFlight.Load()
		if best == nil || load < bestLoad {
			best = w
			bestLoad = load
		}
	}
	return best
}
