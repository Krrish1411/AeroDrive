package tg

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
	"github.com/krrish1411/aerodrive/backend/internal/secrets"
)

type connReadyResult struct {
	ch  chan struct{}
	err error
}

// UserClient maintains a single persistent, auto-reconnecting MTProto user session
// that multiplexes concurrent RPC calls safely without colliding on secrets.enc.
type UserClient struct {
	store                 *secrets.Store
	storeMu               *sync.Mutex
	onExpired             func()
	verifyMu              sync.Mutex
	lastVerifiedHealthyAt time.Time
	revoking              atomic.Bool
	mu                    sync.Mutex
	client                *telegram.Client
	ready                 *connReadyResult
	stopFn                context.CancelFunc
	running               bool
	lastErr               error
	vfsHandler            func(channelID, msgID int64, fileName string)
}

// NewUserClient creates a persistent MTProto user client wrapper.
func NewUserClient(store *secrets.Store, storeMu *sync.Mutex, onExpired func()) *UserClient {
	if storeMu == nil {
		storeMu = &sync.Mutex{}
	}
	return &UserClient{store: store, storeMu: storeMu, onExpired: onExpired}
}

// SetVFSUpdateHandler registers a callback invoked on real-time VFS channel messages.
func (u *UserClient) SetVFSUpdateHandler(fn func(channelID, msgID int64, fileName string)) {
	u.mu.Lock()
	u.vfsHandler = fn
	u.mu.Unlock()
}

func (u *UserClient) dispatchVFSUpdate(channelID, msgID int64, fileName string) {
	u.mu.Lock()
	fn := u.vfsHandler
	u.mu.Unlock()
	if fn != nil {
		fn(channelID, msgID, fileName)
	}
}

// Start eagerly connects the persistent MTProto client in the background.
func (u *UserClient) Start(parentCtx context.Context) {
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	go func() {
		_, _ = u.ensureConnected(parentCtx)
	}()
}

func (u *UserClient) ensureConnected(ctx context.Context) (*telegram.Client, error) {
	u.mu.Lock()
	if u.running && u.client != nil && u.ready != nil {
		rr := u.ready
		c := u.client
		u.mu.Unlock()
		select {
		case <-rr.ch:
			u.mu.Lock()
			err := rr.err
			if err == nil {
				err = u.lastErr
			}
			live := u.client
			u.mu.Unlock()
			if live == nil || rr.err != nil {
				if err != nil {
					return nil, err
				}
				return nil, fmt.Errorf("tg.userClient: connection closed before ready")
			}
			return c, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	u.mu.Unlock()

	if u.store == nil {
		return nil, ErrSessionExpired
	}
	u.storeMu.Lock()
	p, err := u.store.Unseal()
	u.storeMu.Unlock()
	if err != nil || p.APIID <= 0 || p.APIHash == "" || len(p.UserSessionBlob) == 0 {
		return nil, ErrSessionExpired
	}

	u.mu.Lock()
	if u.running && u.client != nil && u.ready != nil {
		rr := u.ready
		c := u.client
		u.mu.Unlock()
		select {
		case <-rr.ch:
			u.mu.Lock()
			live := u.client
			lastErr := rr.err
			if lastErr == nil {
				lastErr = u.lastErr
			}
			u.mu.Unlock()
			if live == nil || rr.err != nil {
				if lastErr != nil {
					return nil, lastErr
				}
				return nil, fmt.Errorf("tg.userClient: connection closed before ready")
			}
			return c, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}

	dispatcher := tg.NewUpdateDispatcher()
	attachVFSUpdateDispatcher(dispatcher, u.dispatchVFSUpdate)
	client := telegram.NewClient(p.APIID, p.APIHash, telegram.Options{
		SessionStorage: NewEncryptedSessionStorage(u.store, u.storeMu, ""),
		Device:         AeroDriveDeviceConfig(),
		UpdateHandler:  dispatcher,
	})
	connCtx, cancel := context.WithCancel(context.Background())
	rr := &connReadyResult{ch: make(chan struct{})}
	u.client = client
	u.stopFn = cancel
	u.ready = rr
	u.running = true
	u.lastErr = nil
	u.mu.Unlock()

	go func() {
		var readyOnce sync.Once
		closeReady := func() { readyOnce.Do(func() { close(rr.ch) }) }
		runErr := client.Run(connCtx, func(runCtx context.Context) error {
			closeReady()
			<-runCtx.Done()
			return nil
		})
		revoked := IsSessionRevokedErr(runErr)
		evictDCInvokersForClient(client)
		u.mu.Lock()
		if runErr != nil && !errors.Is(runErr, context.Canceled) {
			rr.err = runErr
		}
		if u.client == client {
			u.running = false
			u.client = nil
			u.stopFn = nil
			if runErr != nil && !errors.Is(runErr, context.Canceled) {
				u.lastErr = runErr
			}
		}
		u.mu.Unlock()
		closeReady()
		if revoked && u.onExpired != nil {
			go func(e error) {
				if u.handlePotentialRevocation(e) && u.onExpired != nil {
					u.onExpired()
				}
			}(runErr)
		}
	}()

	select {
	case <-rr.ch:
		u.mu.Lock()
		live := u.client
		lastErr := rr.err
		if lastErr == nil {
			lastErr = u.lastErr
		}
		u.mu.Unlock()
		if live == nil || rr.err != nil {
			if IsSessionRevokedErr(lastErr) {
				return nil, fmt.Errorf("%w: %v", ErrSessionExpired, lastErr)
			}
			if lastErr != nil {
				return nil, lastErr
			}
			return nil, fmt.Errorf("tg.userClient: connection closed before ready")
		}
		return client, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Run executes fn concurrently over the single persistent MTProto client.
func (u *UserClient) Run(ctx context.Context, fn func(runCtx context.Context, client *telegram.Client) error) error {
	client, err := u.ensureConnected(ctx)
	if err != nil {
		return err
	}
	runErr := fn(ctx, client)
	if IsSessionRevokedErr(runErr) {
		if u.handlePotentialRevocation(runErr) {
			if u.onExpired != nil {
				u.onExpired()
			}
			return fmt.Errorf("%w: %v", ErrSessionExpired, runErr)
		}
		return runErr
	}
	if isBrokenConnErr(runErr) {
		u.resetIfSame(client)
	}
	return runErr
}

func (u *UserClient) resetIfSame(target *telegram.Client) {
	u.mu.Lock()
	if u.client != target {
		u.mu.Unlock()
		return
	}
	cancel := u.stopFn
	cl := u.client
	u.stopFn = nil
	u.client = nil
	u.ready = nil
	u.running = false
	u.lastErr = nil
	u.mu.Unlock()
	if cl != nil {
		evictDCInvokersForClient(cl)
	}
	if cancel != nil {
		cancel()
	}
}

// Reset cancels the active MTProto connection so the next call reconnects cleanly.
func (u *UserClient) Reset() {
	u.mu.Lock()
	cancel := u.stopFn
	cl := u.client
	u.stopFn = nil
	u.client = nil
	u.ready = nil
	u.running = false
	u.lastErr = nil
	u.mu.Unlock()
	if cl != nil {
		evictDCInvokersForClient(cl)
	}
	if cancel != nil {
		cancel()
	}
}

// Close shuts down the persistent MTProto client cleanly.
func (u *UserClient) Close() {
	u.Reset()
}
