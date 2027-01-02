package syncer

import (
	"context"
	"errors"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func (c *CloudSync) runSerializedFlush(drive string, fn func(string) error) error {
	c.mu.Lock()
	if c.flushing == nil {
		c.flushing = make(map[string]bool)
		c.redirty = make(map[string]bool)
	}
	if c.flushDone == nil {
		c.flushDone = make(map[string]chan struct{})
		c.lastErr = make(map[string]error)
	}
	if c.manualPending == nil {
		c.manualPending = make(map[string]bool)
	}
	if c.flushing[drive] {
		c.redirty[drive] = true
		c.mu.Unlock()
		return nil
	}
	c.flushing[drive] = true
	doneCh := make(chan struct{})
	c.flushDone[drive] = doneCh
	c.flushWG.Add(1)
	c.mu.Unlock()
	var err error
	defer func() {
		c.mu.Lock()
		c.lastErr[drive] = err
		c.flushing[drive] = false
		runManualNow := c.manualPending[drive] && !c.stopped
		delete(c.manualPending, drive)
		needAgain := c.redirty[drive] && !c.stopped
		delete(c.redirty, drive)
		delete(c.flushDone, drive)
		close(doneCh)
		c.mu.Unlock()
		c.flushWG.Done()
		if runManualNow {
			c.FlushManual(drive)
			return
		}
		if needAgain {
			c.scheduleRetry(drive)
		}
	}()
	err = fn(drive)
	return err
}

func (c *CloudSync) runSerializedFlushWait(ctx context.Context, drive string, fn func(string) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.mu.Lock()
	if c.flushing == nil {
		c.flushing = make(map[string]bool)
		c.redirty = make(map[string]bool)
	}
	if c.flushDone == nil {
		c.flushDone = make(map[string]chan struct{})
		c.lastErr = make(map[string]error)
	}
	if c.flushing[drive] {
		c.redirty[drive] = true
		for c.flushing[drive] {
			doneCh := c.flushDone[drive]
			c.mu.Unlock()
			select {
			case <-doneCh:
			case <-ctx.Done():
				return ctx.Err()
			}
			c.mu.Lock()
		}
		err := c.lastErr[drive]
		c.mu.Unlock()
		return err
	}
	c.flushing[drive] = true
	doneCh := make(chan struct{})
	c.flushDone[drive] = doneCh
	c.flushWG.Add(1)
	c.mu.Unlock()
	defer c.flushWG.Done()

	for {
		err := fn(drive)
		c.mu.Lock()
		c.lastErr[drive] = err
		needAgain := c.redirty[drive] && !c.stopped
		delete(c.redirty, drive)
		prevCh := c.flushDone[drive]
		if !needAgain {
			runManualNow := c.manualPending[drive] && !c.stopped
			delete(c.manualPending, drive)
			c.flushing[drive] = false
			delete(c.flushDone, drive)
			close(prevCh)
			c.mu.Unlock()
			if runManualNow {
				c.FlushManual(drive)
			}
			return err
		}
		nextCh := make(chan struct{})
		c.flushDone[drive] = nextCh
		close(prevCh)
		c.mu.Unlock()
	}
}

func (c *CloudSync) runFlushWithRetry(drive string) {
	c.mu.Lock()
	delete(c.idleTimers, drive)
	dirtyAt, hadDirty := c.dirtySince[drive]
	fn := c.onFlush
	c.mu.Unlock()
	if fn == nil {
		c.mu.Lock()
		if !hadDirty || c.dirtySince[drive].Equal(dirtyAt) {
			delete(c.dirtySince, drive)
			delete(c.retryAttempts, drive)
		}
		c.mu.Unlock()
		return
	}
	if err := c.runSerializedFlush(drive, fn); err != nil {
		if errors.Is(err, vfs.ErrVFSSuddenDrop) {
			return
		}
		c.scheduleRetry(drive)
		return
	}
	c.mu.Lock()
	_, timerPending := c.idleTimers[drive]
	if (!hadDirty || c.dirtySince[drive].Equal(dirtyAt)) && !timerPending && !c.redirty[drive] {
		delete(c.dirtySince, drive)
		delete(c.retryAttempts, drive)
	}
	c.mu.Unlock()
}

func (c *CloudSync) scheduleRetry(drive string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.stopped {
		return
	}
	if _, pending := c.idleTimers[drive]; pending {
		return
	}
	attempt := c.retryAttempts[drive]
	c.retryAttempts[drive] = attempt + 1
	delay := DefaultRetryInitial << min(attempt, 4)
	if delay > DefaultRetryMax {
		delay = DefaultRetryMax
	}
	c.idleTimers[drive] = time.AfterFunc(delay, func() {
		c.runFlushWithRetry(drive)
	})
}

// FlushNowContext cancels any pending debounce timer and runs onFlush respecting ctx cancellation before retry.
func (c *CloudSync) FlushNowContext(ctx context.Context, drive string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.mu.Lock()
	if t := c.idleTimers[drive]; t != nil {
		t.Stop()
		delete(c.idleTimers, drive)
	}
	prevDirtyAt, hadDirty := c.dirtySince[drive]
	delete(c.dirtySince, drive)
	fn := c.onFlush
	c.mu.Unlock()
	if fn != nil {
		if err := c.runSerializedFlushWait(ctx, drive, fn); err != nil {
			if hadDirty {
				c.mu.Lock()
				if _, exists := c.dirtySince[drive]; !exists {
					c.dirtySince[drive] = prevDirtyAt
				}
				c.mu.Unlock()
			}
			if ctx.Err() == nil && !errors.Is(err, vfs.ErrVFSSuddenDrop) {
				c.scheduleRetry(drive)
			}
			return err
		}
		c.mu.Lock()
		delete(c.retryAttempts, drive)
		c.mu.Unlock()
	}
	return nil
}
