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
	if c.flushing[drive] {
		c.redirty[drive] = true
		c.mu.Unlock()
		return nil
	}
	c.flushing[drive] = true
	c.flushWG.Add(1)
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.flushing[drive] = false
		needAgain := c.redirty[drive] && !c.stopped
		delete(c.redirty, drive)
		c.mu.Unlock()
		c.flushWG.Done()
		if needAgain {
			c.scheduleRetry(drive)
		}
	}()
	return fn(drive)
}

func (c *CloudSync) runFlushWithRetry(drive string) {
	c.mu.Lock()
	delete(c.idleTimers, drive)
	fn := c.onFlush
	c.mu.Unlock()
	if fn == nil {
		c.mu.Lock()
		delete(c.dirtySince, drive)
		delete(c.retryAttempts, drive)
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
	delete(c.dirtySince, drive)
	delete(c.retryAttempts, drive)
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
	delete(c.dirtySince, drive)
	fn := c.onFlush
	c.mu.Unlock()
	if fn != nil {
		if err := c.runSerializedFlush(drive, fn); err != nil {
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
