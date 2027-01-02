package tg

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
)

// BotMTProtoClient maintains a lazy MTProto session authenticated via Auth().Bot.
type BotMTProtoClient struct {
	apiID   int
	apiHash string
	token   string
	storage session.Storage

	mu      sync.Mutex
	client  *telegram.Client
	readyCh chan struct{}
	stopFn  context.CancelFunc
	running bool
	closed  bool
	lastErr error
}

// NewBotMTProtoClient constructs a lazy MTProto bot worker client.
// When storage is provided it persists the bot auth key across restarts.
func NewBotMTProtoClient(apiID int, apiHash, token string, storage ...session.Storage) *BotMTProtoClient {
	var st session.Storage
	if len(storage) > 0 {
		st = storage[0]
	}
	return &BotMTProtoClient{apiID: apiID, apiHash: apiHash, token: token, storage: st}
}

func (c *BotMTProtoClient) ensureConnected(ctx context.Context) (*telegram.Client, error) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, errors.New("tg.botClient: closed")
	}
	if c.running && c.client != nil && c.readyCh != nil {
		ch, cl := c.readyCh, c.client
		c.mu.Unlock()
		select {
		case <-ch:
			c.mu.Lock()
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
			return nil, ctx.Err()
		}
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
	c.mu.Unlock()

	go func() {
		var readyOnce sync.Once
		closeReady := func() { readyOnce.Do(func() { close(readyCh) }) }
		runErr := client.Run(connCtx, func(runCtx context.Context) error {
			if _, err := client.Auth().Bot(runCtx, c.token); err != nil {
				return fmt.Errorf("tg.botClient: auth bot: %w", err)
			}
			closeReady()
			<-runCtx.Done()
			return nil
		})
		c.mu.Lock()
		if c.client == client {
			c.running = false
			c.client = nil
			c.stopFn = nil
			if runErr != nil && !errors.Is(runErr, context.Canceled) {
				c.lastErr = runErr
			}
		}
		c.mu.Unlock()
		closeReady()
	}()

	select {
	case <-readyCh:
		c.mu.Lock()
		live, err := c.client, c.lastErr
		c.mu.Unlock()
		if live == nil {
			if err != nil {
				return nil, err
			}
			return nil, errors.New("tg.botClient: closed before ready")
		}
		return client, nil
	case <-ctx.Done():
		c.mu.Lock()
		if c.client == client {
			c.running = false
			c.client = nil
			c.stopFn = nil
		}
		c.mu.Unlock()
		cancel()
		return nil, ctx.Err()
	}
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
	c.stopFn = nil
	c.client = nil
	c.running = false
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}
