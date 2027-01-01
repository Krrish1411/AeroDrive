package tg

import (
	"context"
	"time"

	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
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

var floodWaitObserver func(time.Duration)

// SetFloodWaitObserver registers an optional hook called whenever Telegram returns FLOOD_WAIT.
func SetFloodWaitObserver(fn func(time.Duration)) {
	floodWaitObserver = fn
}

func withFloodWaitRetry(ctx context.Context, fn func() error) error {
	for attempt := 0; attempt < 3; attempt++ {
		err := fn()
		if err == nil {
			return nil
		}
		wait, ok := tgerr.AsFloodWait(err)
		if ok && wait > 0 && floodWaitObserver != nil {
			floodWaitObserver(wait)
		}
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
