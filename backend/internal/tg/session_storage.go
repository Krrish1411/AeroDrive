package tg

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/gotd/td/session"
	"github.com/krrish1411/aerodrive/backend/internal/secrets"
)

// EncryptedSessionStorage adapts secrets.Store to gotd/td's session.Storage interface.
// When botID is empty it persists UserSessionBlob; otherwise it persists BotSessions[botID].
type EncryptedSessionStorage struct {
	store *secrets.Store
	mu    *sync.Mutex
	botID string
}

var _ session.Storage = (*EncryptedSessionStorage)(nil)

// NewEncryptedSessionStorage returns a gotd/td session.Storage backed by secrets.Store.
// Share the same mu pointer across user and bot adapters writing to the same store.
func NewEncryptedSessionStorage(store *secrets.Store, mu *sync.Mutex, botID string) *EncryptedSessionStorage {
	if mu == nil {
		mu = &sync.Mutex{}
	}
	return &EncryptedSessionStorage{
		store: store,
		mu:    mu,
		botID: botID,
	}
}

// LoadSession loads the encrypted MTProto session bytes from secrets.Store.
func (s *EncryptedSessionStorage) LoadSession(_ context.Context) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	payload, err := s.store.Unseal()
	if err != nil {
		if errors.Is(err, secrets.ErrNotFound) {
			return nil, session.ErrNotFound
		}
		return nil, fmt.Errorf("tg.session.load: %w", err)
	}

	var blob []byte
	if s.botID == "" {
		blob = payload.UserSessionBlob
	} else if payload.BotSessions != nil {
		blob = payload.BotSessions[s.botID]
	}

	if len(blob) == 0 {
		return nil, session.ErrNotFound
	}
	out := make([]byte, len(blob))
	copy(out, blob)
	return out, nil
}

// StoreSession encrypts and persists the MTProto session bytes in secrets.Store.
func (s *EncryptedSessionStorage) StoreSession(_ context.Context, data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	payload, err := s.store.Unseal()
	if err != nil && !errors.Is(err, secrets.ErrNotFound) {
		return fmt.Errorf("tg.session.store: unseal: %w", err)
	}

	cloned := make([]byte, len(data))
	copy(cloned, data)

	if s.botID == "" {
		payload.UserSessionBlob = cloned
	} else {
		if payload.BotSessions == nil {
			payload.BotSessions = make(map[string][]byte)
		}
		payload.BotSessions[s.botID] = cloned
	}

	if err := s.store.Seal(payload); err != nil {
		return fmt.Errorf("tg.session.store: seal: %w", err)
	}
	return nil
}
