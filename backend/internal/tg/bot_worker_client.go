package tg

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
)

const (
	defaultBotRetryBase = 2 * time.Second
	maxBotRetryDelay    = 60 * time.Second
)

// BotMTProtoClient maintains a lazy MTProto session authenticated via Auth().Bot.
type BotMTProtoClient struct {
	apiID     int
	apiHash   string
	token     string
	storage   session.Storage
	retryBase time.Duration
	connectFn func(ctx context.Context, cl *telegram.Client, token string) error
	onAuthOK  func()
	onAuthErr func(error)

	mu          sync.Mutex
	client      *telegram.Client
	readyCh     chan struct{}
	stopFn      context.CancelFunc
	running     bool
	closed      bool
	lastErr     error
	waiters     int
	failStreak  int
	nextRetryAt time.Time
}

// NewBotMTProtoClient constructs a lazy MTProto bot worker client.
// When storage is provided it persists the bot auth key across restarts.
func NewBotMTProtoClient(apiID int, apiHash, token string, storage ...session.Storage) *BotMTProtoClient {
	var st session.Storage
	if len(storage) > 0 {
		st = storage[0]
	}
	return &BotMTProtoClient{apiID: apiID, apiHash: apiHash, token: token, storage: st, retryBase: defaultBotRetryBase}
}

// SetHealthCallbacks attaches optional callbacks notified when bot auth succeeds or fails.
func (c *BotMTProtoClient) SetHealthCallbacks(onOK func(), onErr func(error)) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.onAuthOK = onOK
	c.onAuthErr = onErr
	c.mu.Unlock()
}

func (c *BotMTProtoClient) recordConnectFailureLocked(err error) {
	c.lastErr = err
	c.failStreak++
	base := c.retryBase
	if base <= 0 {
		base = defaultBotRetryBase
	}
	shift := c.failStreak - 1
	if shift > 6 {
		shift = 6
	}
	delay := base * time.Duration(1<<shift)
	if delay > maxBotRetryDelay {
		delay = maxBotRetryDelay
	}
	c.nextRetryAt = time.Now().Add(delay)
}

func (c *BotMTProtoClient) waitForReady(ctx context.Context, cl *telegram.Client, ch chan struct{}, cancel context.CancelFunc) (*telegram.Client, error) {
	select {
	case <-ch:
		c.mu.Lock()
		if c.waiters > 0 {
			c.waiters--
		}
		live, err := c.client, c.lastErr
		c.mu.Unlock()
		if live == nil {
			if err != nil {
				return nil, err
			}
			return nil, errors.New("tg.botClient: disconnected before ready")
		}
		return cl, nil
	case <-ctx.Done():
		var toCancel context.CancelFunc
		c.mu.Lock()
		if c.waiters > 0 {
			c.waiters--
		}
		if c.client == cl && c.waiters == 0 {
			select {
			case <-ch:
			default:
				c.running = false
				c.client = nil
				toCancel = c.stopFn
				c.stopFn = nil
			}
		}
		c.mu.Unlock()
		if toCancel != nil {
			toCancel()
		}
		return nil, ctx.Err()
	}
}

func (c *BotMTProtoClient) ensureConnected(ctx context.Context) (*telegram.Client, error) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, errors.New("tg.botClient: closed")
	}
	if c.running && c.client != nil && c.readyCh != nil {
		ch, cl, cancel := c.readyCh, c.client, c.stopFn
		c.waiters++
		c.mu.Unlock()
		return c.waitForReady(ctx, cl, ch, cancel)
	}
	if !c.nextRetryAt.IsZero() && time.Now().Before(c.nextRetryAt) {
		err := c.lastErr
		wait := time.Until(c.nextRetryAt).Round(time.Millisecond)
		c.mu.Unlock()
		if err != nil {
			return nil, fmt.Errorf("tg.botClient: reconnect backoff (%s): %w", wait, err)
		}
		return nil, fmt.Errorf("tg.botClient: reconnect backoff (%s)", wait)
	}
	if c.apiID <= 0 || c.apiHash == "" || c.token == "" {
		c.mu.Unlock()
		return nil, errors.New("tg.botClient: missing credentials or bot token")
	}
	st := c.storage
	if st == nil {
		st = &session.StorageMemory{}
	}
	client := telegram.NewClient(c.apiID, c.apiHash, telegram.Options{
		SessionStorage: st,
		Device:         AeroDriveDeviceConfig(),
	})
	connCtx, cancel := context.WithCancel(context.Background())
	readyCh := make(chan struct{})
	c.client = client
	c.stopFn = cancel
	c.readyCh = readyCh
	c.running = true
	c.lastErr = nil
	c.waiters = 1
	connectFn := c.connectFn
	c.mu.Unlock()

	go func() {
		var readyOnce sync.Once
		closeReady := func() { readyOnce.Do(func() { close(readyCh) }) }
		var runErr error
		if connectFn != nil {
			runErr = connectFn(connCtx, client, c.token)
			if runErr == nil {
				c.mu.Lock()
				var okCB func()
				if c.client == client {
					c.failStreak = 0
					c.nextRetryAt = time.Time{}
					okCB = c.onAuthOK
				}
				c.mu.Unlock()
				if okCB != nil {
					okCB()
				}
				closeReady()
				<-connCtx.Done()
			}
		} else {
			runErr = client.Run(connCtx, func(runCtx context.Context) error {
				if _, err := client.Auth().Bot(runCtx, c.token); err != nil {
					return fmt.Errorf("tg.botClient: auth bot: %w", err)
				}
				c.mu.Lock()
				var okCB func()
				if c.client == client {
					c.failStreak = 0
					c.nextRetryAt = time.Time{}
					okCB = c.onAuthOK
				}
				c.mu.Unlock()
				if okCB != nil {
					okCB()
				}
				closeReady()
				<-runCtx.Done()
				return nil
			})
		}
		evictDCInvokersForClient(client)
		var errCB func(error)
		c.mu.Lock()
		if c.client == client {
			c.running = false
			c.client = nil
			c.stopFn = nil
			if runErr != nil && !errors.Is(runErr, context.Canceled) {
				c.recordConnectFailureLocked(runErr)
				errCB = c.onAuthErr
			}
		}
		c.mu.Unlock()
		if errCB != nil {
			errCB(runErr)
		}
		closeReady()
	}()

	return c.waitForReady(ctx, client, readyCh, cancel)
}

// Run executes fn against the authenticated bot MTProto client.
func (c *BotMTProtoClient) Run(ctx context.Context, fn func(context.Context, *telegram.Client) error) error {
	if c == nil {
		return errors.New("tg.botClient: nil client")
	}
	client, err := c.ensureConnected(ctx)
	if err != nil {
		return err
	}
	return fn(ctx, client)
}

// Close shuts down the bot MTProto session idempotently.
func (c *BotMTProtoClient) Close() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.closed = true
	cancel := c.stopFn
	cl := c.client
	c.stopFn = nil
	c.client = nil
	c.running = false
	c.mu.Unlock()
	if cl != nil {
		evictDCInvokersForClient(cl)
	}
	if cancel != nil {
		cancel()
	}
}
