package tg

import (
	"context"
	"time"

	"github.com/gotd/td/tgerr"
)

type forcePullKey struct{}

// WithForcePull marks ctx so PullLatestVFSSnapshots bypasses last_pulled_* skips.
func WithForcePull(ctx context.Context) context.Context {
	return context.WithValue(ctx, forcePullKey{}, true)
}

func isForcePull(ctx context.Context) bool {
	v, _ := ctx.Value(forcePullKey{}).(bool)
	return v
}

func withFloodWaitRetry(ctx context.Context, fn func() error) error {
	for attempt := 0; attempt < 3; attempt++ {
		err := fn()
		if err == nil {
			return nil
		}
		wait, ok := tgerr.AsFloodWait(err)
		if !ok || wait <= 0 || wait > 45*time.Second || attempt == 2 {
			return err
		}
		timer := time.NewTimer(wait + time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return nil
}
