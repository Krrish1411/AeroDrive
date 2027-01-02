package tg

import (
	"context"
	"math/rand/v2"
	"sync/atomic"
	"time"

	"github.com/gotd/td/tg"
)

func fetchChannelHistoryFallback(ctx context.Context, api *tg.Client, peer tg.InputPeerClass) []tg.MessageClass {
	hist, err := api.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{Peer: peer, Limit: 40})
	if err != nil {
		return nil
	}
	switch hh := hist.(type) {
	case *tg.MessagesChannelMessages:
		return hh.Messages
	case *tg.MessagesMessages:
		return hh.Messages
	case *tg.MessagesMessagesSlice:
		return hh.Messages
	}
	return nil
}

type forcePullKey struct{}

// WithForcePull marks ctx so PullLatestVFSSnapshots bypasses last_pulled_* skips.
func WithForcePull(ctx context.Context) context.Context {
	return context.WithValue(ctx, forcePullKey{}, true)
}

func isForcePull(ctx context.Context) bool {
	v, _ := ctx.Value(forcePullKey{}).(bool)
	return v
}

var floodWaitObserver atomic.Pointer[func(time.Duration)]

// SetFloodWaitObserver registers an optional hook called whenever Telegram returns FLOOD_WAIT.
func SetFloodWaitObserver(fn func(time.Duration)) {
	if fn == nil {
		floodWaitObserver.Store(nil)
		return
	}
	f := fn
	floodWaitObserver.Store(&f)
}

func withFloodWaitRetry(ctx context.Context, fn func() error) error {
	for attempt := 0; attempt < 3; attempt++ {
		err := fn()
		if err == nil {
			return nil
		}
		wait, _, ok := parseFloodWait(err)
		if ok && wait > 0 {
			if ptr := floodWaitObserver.Load(); ptr != nil && *ptr != nil {
				(*ptr)(wait)
			}
		}
		if !ok || wait <= 0 || wait > 45*time.Second || attempt == 2 {
			return err
		}
		jitter := time.Duration(250+rand.IntN(1251)) * time.Millisecond
		timer := time.NewTimer(wait + time.Second + jitter)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return nil
}
