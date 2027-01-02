package engine

import (
	"context"
	"runtime/debug"
	"sync"
	"sync/atomic"
)

// ChunkSize is the exact MTProto part/chunk buffer size (512 KB).
const ChunkSize = 512 * 1024

// ChunkBuf is a pooled 512 KB byte slice managed by RAMBudgetPool.
type ChunkBuf struct {
	Data      []byte
	N         int
	Sensitive bool
}

// RAMBudgetPool bounds in-flight 512 KB chunk allocations via a semaphore + sync.Pool.
type RAMBudgetPool struct {
	maxSlots        int
	inUse           atomic.Int64
	activeDownloads atomic.Int64
	sem             chan struct{}
	pool            sync.Pool
	wakeMu          sync.Mutex
	wakeCh          chan struct{}
}

// WaitSignal returns a channel closed when a buffer slot is next released.
func (p *RAMBudgetPool) WaitSignal() <-chan struct{} {
	if p == nil {
		return nil
	}
	p.wakeMu.Lock()
	if p.wakeCh == nil {
		p.wakeCh = make(chan struct{})
	}
	ch := p.wakeCh
	p.wakeMu.Unlock()
	return ch
}

func (p *RAMBudgetPool) signalWaiters() {
	p.wakeMu.Lock()
	if p.wakeCh != nil {
		close(p.wakeCh)
		p.wakeCh = make(chan struct{})
	}
	p.wakeMu.Unlock()
}

// BeginDownload registers an active download pipeline so out-of-order chunks reserve head-of-line slots.
func (p *RAMBudgetPool) BeginDownload() {
	if p != nil {
		p.activeDownloads.Add(1)
	}
}

// EndDownload unregisters an active download pipeline.
func (p *RAMBudgetPool) EndDownload() {
	if p != nil {
		p.activeDownloads.Add(-1)
	}
}

// TryAcquireSpeculative leases a buffer only if enough slots remain free for active downloads' head chunks.
func (p *RAMBudgetPool) TryAcquireSpeculative() (*ChunkBuf, bool) {
	if p == nil {
		return nil, false
	}
	reserve := p.activeDownloads.Load()
	if reserve < 1 {
		reserve = 1
	}
	if int64(p.maxSlots)-p.inUse.Load() <= reserve {
		return nil, false
	}
	select {
	case p.sem <- struct{}{}:
		buf := p.pool.Get().(*ChunkBuf)
		buf.N = 0
		buf.Sensitive = false
		p.inUse.Add(1)
		return buf, true
	default:
		return nil, false
	}
}

// NewRAMBudgetPool configures GOMEMLIMIT and builds a bounded 512 KB chunk pool.
// On 64 MB Android this yields ~80 slots; on 256 MB Desktop ~464 slots (minimum 12).
func NewRAMBudgetPool(ramCapMB int) *RAMBudgetPool {
	if ramCapMB < 32 {
		ramCapMB = 32
	}
	debug.SetMemoryLimit(int64(ramCapMB) << 20)

	usableMB := ramCapMB - 24
	if usableMB < 6 {
		usableMB = 6
	}
	maxSlots := int((int64(usableMB) * 1024 * 1024) / int64(ChunkSize))
	if maxSlots < 12 {
		maxSlots = 12
	}

	p := &RAMBudgetPool{
		maxSlots: maxSlots,
		sem:      make(chan struct{}, maxSlots),
	}
	p.pool = sync.Pool{
		New: func() any {
			return &ChunkBuf{Data: make([]byte, ChunkSize)}
		},
	}
	return p
}

// NewRAMBudgetPoolWithSlots constructs a pool with an explicit slot cap (useful for tests).
func NewRAMBudgetPoolWithSlots(maxSlots int) *RAMBudgetPool {
	if maxSlots < 1 {
		maxSlots = 1
	}
	p := &RAMBudgetPool{
		maxSlots: maxSlots,
		sem:      make(chan struct{}, maxSlots),
	}
	p.pool = sync.Pool{
		New: func() any {
			return &ChunkBuf{Data: make([]byte, ChunkSize)}
		},
	}
	return p
}

// MaxSlots returns the maximum number of concurrently leased 512 KB buffers.
func (p *RAMBudgetPool) MaxSlots() int {
	return p.maxSlots
}

// Capacity returns the maximum number of concurrently leased 512 KB buffers.
func (p *RAMBudgetPool) Capacity() int {
	return p.maxSlots
}

// InUse returns the number of currently leased buffers.
func (p *RAMBudgetPool) InUse() int64 {
	return p.inUse.Load()
}

// UsedBytes returns the active RAM budget currently held by leased buffers.
func (p *RAMBudgetPool) UsedBytes() int64 {
	return p.inUse.Load() * ChunkSize
}

// Acquire blocks until a 512 KB slot is available or ctx is cancelled.
func (p *RAMBudgetPool) Acquire(ctx context.Context) (*ChunkBuf, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case p.sem <- struct{}{}:
	}

	buf := p.pool.Get().(*ChunkBuf)
	buf.N = 0
	buf.Sensitive = false
	p.inUse.Add(1)
	return buf, nil
}

// Release zeroes sensitive Vault buffers, returns the slice to sync.Pool, and frees the slot.
func (p *RAMBudgetPool) Release(buf *ChunkBuf) {
	if buf == nil {
		return
	}
	if buf.Sensitive {
		clear(buf.Data)
		buf.Sensitive = false
	}
	buf.N = 0
	p.inUse.Add(-1)
	p.pool.Put(buf)
	<-p.sem
	p.signalWaiters()
}

// RecommendedWindow returns the adaptive lookahead window size for the given RAM cap.
// Desktop (256 MB+) = 32 chunks (16 MB); Android (64 MB) = 12 chunks (6 MB).
func RecommendedWindow(ramCapMB int) int {
	if ramCapMB >= 128 {
		return 32
	}
	return 12
}
