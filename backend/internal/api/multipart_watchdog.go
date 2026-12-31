package api

import (
	"context"
	"sync/atomic"
	"time"
)

func startPartStallWatchdog(
	parent context.Context,
	lastActivity *atomic.Int64,
	isPaused *atomic.Bool,
	stallTimeout time.Duration,
) (context.Context, func()) {
	partCtx, partCancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		t := time.NewTicker(15 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-partCtx.Done():
				return
			case <-t.C:
				if isPaused.Load() {
					lastActivity.Store(time.Now().UnixNano())
					continue
				}
				if time.Since(time.Unix(0, lastActivity.Load())) > stallTimeout {
					partCancel()
					return
				}
			}
		}
	}()
	return partCtx, func() {
		close(done)
		partCancel()
	}
}
