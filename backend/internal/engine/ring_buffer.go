package engine

import (
	"context"
	"fmt"
	"io"
	"sync"
)

// ReorderRing collects out-of-order downloaded chunks (n..n+window) and flushes them
// strictly sequentially to dst, releasing each 512 KB buffer back to RAMBudgetPool immediately.
type ReorderRing struct {
	mu          sync.Mutex
	cond        *sync.Cond
	pool        *RAMBudgetPool
	nextSeq     int64
	pending     map[int64]*ChunkBuf
	closed      bool
	err         error
	flushed     int64
	maxWindow   int
	wakeCh      chan struct{}
}

// WaitSignal returns a channel closed when Drain advances nextSeq or the ring closes/aborts.
func (r *ReorderRing) WaitSignal() <-chan struct{} {
	r.mu.Lock()
	if r.wakeCh == nil {
		r.wakeCh = make(chan struct{})
	}
	ch := r.wakeCh
	r.mu.Unlock()
	return ch
}

func (r *ReorderRing) broadcastLocked() {
	if r.wakeCh != nil {
		close(r.wakeCh)
		r.wakeCh = make(chan struct{})
	}
	r.cond.Broadcast()
}

// NewReorderRing constructs a ReorderRing starting at startSeq with lookahead maxWindow.
func NewReorderRing(pool *RAMBudgetPool, startSeq int64, maxWindow int) *ReorderRing {
	if maxWindow < 1 {
		maxWindow = 12
	}
	r := &ReorderRing{
		pool:      pool,
		nextSeq:   startSeq,
		pending:   make(map[int64]*ChunkBuf, maxWindow),
		maxWindow: maxWindow,
	}
	r.cond = sync.NewCond(&r.mu)
	return r
}

// NextSeq returns the next sequential chunk index expected by Drain.
func (r *ReorderRing) NextSeq() int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.nextSeq
}

// Reserve blocks until seq falls within the active lookahead window [nextSeq, nextSeq+maxWindow)
// so workers never exhaust RAMBudgetPool slots on far-ahead chunks while nextSeq is still waiting.
func (r *ReorderRing) Reserve(ctx context.Context, seq int64) error {
	stopWake := context.AfterFunc(ctx, func() {
		r.mu.Lock()
		r.cond.Broadcast()
		r.mu.Unlock()
	})
	defer stopWake()

	r.mu.Lock()
	defer r.mu.Unlock()
	for !r.closed && r.err == nil && seq >= r.nextSeq+int64(r.maxWindow) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		r.cond.Wait()
	}
	if r.closed || r.err != nil {
		if r.err != nil {
			return r.err
		}
		return context.Canceled
	}
	return nil
}

// Push inserts a downloaded chunk at seq, applying backpressure if beyond the lookahead window.
func (r *ReorderRing) Push(ctx context.Context, seq int64, buf *ChunkBuf) error {
	stopWake := context.AfterFunc(ctx, func() {
		r.mu.Lock()
		r.cond.Broadcast()
		r.mu.Unlock()
	})
	defer stopWake()

	r.mu.Lock()
	for !r.closed && r.err == nil && seq >= r.nextSeq+int64(r.maxWindow) {
		if ctx.Err() != nil {
			r.mu.Unlock()
			r.pool.Release(buf)
			return ctx.Err()
		}
		r.cond.Wait()
	}
	if r.closed || r.err != nil {
		err := r.err
		r.mu.Unlock()
		r.pool.Release(buf)
		if err != nil {
			return err
		}
		return context.Canceled
	}
	if seq < r.nextSeq {
		r.mu.Unlock()
		r.pool.Release(buf)
		return nil
	}
	old := r.pending[seq]
	r.pending[seq] = buf
	r.broadcastLocked()
	r.mu.Unlock()
	if old != nil && old != buf {
		r.pool.Release(old)
	}
	return nil
}

// Close marks no further chunks will be pushed.
func (r *ReorderRing) Close() {
	r.mu.Lock()
	r.closed = true
	r.broadcastLocked()
	r.mu.Unlock()
}

// Abort cancels the ring with err and releases all buffered chunks back to the pool.
func (r *ReorderRing) Abort(err error) {
	r.mu.Lock()
	if r.err == nil {
		r.err = err
	}
	r.closed = true
	toRelease := make([]*ChunkBuf, 0, len(r.pending))
	for seq, buf := range r.pending {
		toRelease = append(toRelease, buf)
		delete(r.pending, seq)
	}
	r.broadcastLocked()
	r.mu.Unlock()

	for _, buf := range toRelease {
		r.pool.Release(buf)
	}
}

// Drain writes chunks in strict sequential order to dst until Close() is reached or an error occurs.
func (r *ReorderRing) Drain(ctx context.Context, dst io.Writer, onFlush func(totalFlushed int64)) error {
	stopWake := context.AfterFunc(ctx, func() {
		r.mu.Lock()
		r.cond.Broadcast()
		r.mu.Unlock()
	})
	defer stopWake()

	for {
		r.mu.Lock()
		for r.pending[r.nextSeq] == nil && !r.closed && r.err == nil {
			if ctx.Err() != nil {
				r.err = ctx.Err()
				break
			}
			r.cond.Wait()
		}

		if r.err != nil {
			err := r.err
			r.releasePendingLocked()
			r.cond.Broadcast()
			r.mu.Unlock()
			return err
		}

		buf := r.pending[r.nextSeq]
		if buf == nil && r.closed {
			r.releasePendingLocked()
			r.mu.Unlock()
			return nil
		}

		delete(r.pending, r.nextSeq)
		r.nextSeq++
		r.broadcastLocked()
		r.mu.Unlock()

		n := buf.N
		if n > 0 {
			written, err := dst.Write(buf.Data[:n])
			r.pool.Release(buf)
			if err != nil {
				r.Abort(fmt.Errorf("engine.ring.write: %w", err))
				return err
			}
			r.mu.Lock()
			r.flushed += int64(written)
			total := r.flushed
			r.mu.Unlock()
			if onFlush != nil {
				onFlush(total)
			}
		} else {
			r.pool.Release(buf)
		}
	}
}

// Flushed returns the exact number of sequential bytes written so far.
func (r *ReorderRing) Flushed() int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.flushed
}

func (r *ReorderRing) releasePendingLocked() {
	for seq, buf := range r.pending {
		r.pool.Release(buf)
		delete(r.pending, seq)
	}
}
