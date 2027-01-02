package tg

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/krrish1411/aerodrive/backend/internal/secrets"
)

// MaxBotWorkers caps the number of local worker bots in the hybrid pool.
const MaxBotWorkers = 10

// ErrMaxBotsReached is returned when adding another bot exceeds MaxBotWorkers.
var (
	ErrMaxBotsReached = errors.New("ERR_MAX_BOTS_REACHED")
	ErrDuplicateBot   = errors.New("ERR_DUPLICATE_BOT")
)

// BotAdminRights mirrors the exact minimal Telegram admin permissions for upload bots.
type BotAdminRights struct {
	PostMessages   bool `json:"post_messages"`
	EditMessages   bool `json:"edit_messages"`
	DeleteMessages bool `json:"delete_messages"`
	ManageTopics   bool `json:"manage_topics"`
	BanUsers       bool `json:"ban_users"`
}

// MinimalBotAdminRights returns the locked minimal admin rights set.
func MinimalBotAdminRights() BotAdminRights {
	return BotAdminRights{
		PostMessages:   true,
		EditMessages:   true,
		DeleteMessages: true,
		ManageTopics:   false,
		BanUsers:       false,
	}
}

// BotInfo is the secret-free public DTO returned by GET /api/v1/bots.
type BotInfo struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Username string `json:"username"`
	Enabled  bool   `json:"enabled"`
	Degraded bool   `json:"degraded"`
}

// BotProvisioner abstracts Telegram bot validation and group admin promotion RPCs.
type BotProvisioner interface {
	ValidateBotToken(ctx context.Context, rawToken string) (botUserID int64, username string, err error)
	PromoteBotAdmin(ctx context.Context, botUserID int64, rights BotAdminRights) error
}

// BotManager validates, promotes, persists locally, and pools up to 10 worker bots.
type BotManager struct {
	store       *secrets.Store
	storeMu     *sync.Mutex
	pool        *WorkerPool
	provisioner BotProvisioner
	mu          sync.RWMutex
	degraded    map[string]bool
}

// NewBotManager constructs a BotManager backed by OS-encrypted secrets.Store.
func NewBotManager(store *secrets.Store, storeMu *sync.Mutex, pool *WorkerPool, prov BotProvisioner) *BotManager {
	if storeMu == nil {
		storeMu = &sync.Mutex{}
	}
	return &BotManager{
		store:       store,
		storeMu:     storeMu,
		pool:        pool,
		provisioner: prov,
		degraded:    make(map[string]bool),
	}
}

// HydratePool loads enabled bot credentials from secrets.Store into WorkerPool.
func (m *BotManager) HydratePool() error {
	if m == nil || m.store == nil || m.pool == nil {
		return nil
	}
	m.storeMu.Lock()
	payload, err := m.store.Unseal()
	m.storeMu.Unlock()
	if err != nil {
		if errors.Is(err, secrets.ErrNotFound) {
			return nil
		}
		return fmt.Errorf("tg.bots.hydrate: %w", err)
	}
	drainCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	m.pool.DrainAndClearBots(drainCtx)
	cancel()
	for _, b := range payload.BotTokens {
		if !b.Enabled || strings.TrimSpace(b.Token) == "" {
			continue
		}
		var botClient *BotMTProtoClient
		connected := false
		if payload.APIID > 0 && strings.TrimSpace(payload.APIHash) != "" {
			botClient = NewBotMTProtoClient(payload.APIID, payload.APIHash, strings.TrimSpace(b.Token), NewEncryptedSessionStorage(m.store, m.storeMu, b.ID))
			connected = true
		}
		m.pool.Register(&Worker{ID: b.ID, Label: b.Label, IsBot: true, Enabled: true, Connected: connected, Client: botClient})
	}
	return nil
}

// ListBots returns all configured bots without exposing raw bot tokens.
func (m *BotManager) ListBots() ([]BotInfo, error) {
	m.storeMu.Lock()
	payload, err := m.store.Unseal()
	m.storeMu.Unlock()
	if err != nil {
		if errors.Is(err, secrets.ErrNotFound) {
			return []BotInfo{}, nil
		}
		return nil, fmt.Errorf("tg.bots.list: %w", err)
	}

	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]BotInfo, 0, len(payload.BotTokens))
	for _, b := range payload.BotTokens {
		deg := m.degraded[b.ID]
		if !deg && m.pool != nil {
			deg = m.pool.IsDegraded(b.ID)
		}
		out = append(out, BotInfo{
			ID:       b.ID,
			Label:    b.Label,
			Username: b.Username,
			Enabled:  b.Enabled,
			Degraded: deg,
		})
	}
	return out, nil
}

// AddBot validates rawToken, promotes minimal admin rights, encrypts locally, and registers in WorkerPool.
func (m *BotManager) AddBot(ctx context.Context, label, rawToken string) (BotInfo, error) {
	token := strings.TrimSpace(rawToken)
	if token == "" {
		return BotInfo{}, fmt.Errorf("tg.bots.add: empty bot token")
	}
	if m.provisioner == nil {
		return BotInfo{}, fmt.Errorf("tg.bots.add: bot provisioner not configured")
	}
	if err := m.checkBotCapAndDup(token, ""); err != nil {
		return BotInfo{}, err
	}
	botUserID, username, err := m.provisioner.ValidateBotToken(ctx, token)
	if err != nil {
		return BotInfo{}, fmt.Errorf("tg.bots.add: validate token: %w", err)
	}
	if err := m.checkBotCapAndDup(token, username); err != nil {
		return BotInfo{}, err
	}
	if err := m.provisioner.PromoteBotAdmin(ctx, botUserID, MinimalBotAdminRights()); err != nil {
		return BotInfo{}, fmt.Errorf("tg.bots.add: promote admin: %w", err)
	}

	id := "bot-" + uuid.NewString()[:8]
	lbl := strings.TrimSpace(label)
	if lbl == "" {
		lbl = username
	}
	cred := secrets.BotCredential{ID: id, Label: lbl, Token: token, Username: username, Enabled: true}

	m.storeMu.Lock()
	payload, err := m.store.Unseal()
	if err != nil && !errors.Is(err, secrets.ErrNotFound) {
		m.storeMu.Unlock()
		return BotInfo{}, fmt.Errorf("tg.bots.add: unseal: %w", err)
	}
	if err := validateBotPayload(payload.BotTokens, token, username); err != nil {
		m.storeMu.Unlock()
		return BotInfo{}, err
	}
	apiID, apiHash := payload.APIID, strings.TrimSpace(payload.APIHash)
	payload.BotTokens = append(payload.BotTokens, cred)
	if err := m.store.Seal(payload); err != nil {
		m.storeMu.Unlock()
		return BotInfo{}, fmt.Errorf("tg.bots.add: seal: %w", err)
	}
	m.storeMu.Unlock()

	if m.pool != nil {
		var botClient *BotMTProtoClient
		connected := false
		if apiID > 0 && apiHash != "" {
			botClient = NewBotMTProtoClient(apiID, apiHash, token, NewEncryptedSessionStorage(m.store, m.storeMu, id))
			connected = true
		}
		m.pool.Register(&Worker{ID: id, Label: lbl, IsBot: true, Enabled: true, Connected: connected, Client: botClient})
	}
	return BotInfo{ID: id, Label: lbl, Username: username, Enabled: true}, nil
}

// RemoveBot drains the worker, deletes its token and session blob from secrets.Store.
func (m *BotManager) RemoveBot(ctx context.Context, id string) error {
	m.storeMu.Lock()
	payload, err := m.store.Unseal()
	if err != nil {
		m.storeMu.Unlock()
		if errors.Is(err, secrets.ErrNotFound) {
			return ErrWorkerNotFound
		}
		return fmt.Errorf("tg.bots.remove: unseal: %w", err)
	}

	next := make([]secrets.BotCredential, 0, len(payload.BotTokens))
	var removedToken string
	found := false
	for _, b := range payload.BotTokens {
		if b.ID == id {
			found = true
			removedToken = b.Token
			continue
		}
		next = append(next, b)
	}
	if !found {
		m.storeMu.Unlock()
		return ErrWorkerNotFound
	}
	payload.BotTokens = next
	if payload.BotSessions != nil {
		delete(payload.BotSessions, id)
	}
	if err := m.store.Seal(payload); err != nil {
		m.storeMu.Unlock()
		return fmt.Errorf("tg.bots.remove: seal: %w", err)
	}
	m.storeMu.Unlock()

	if m.pool != nil {
		_ = m.pool.RemoveWorker(ctx, id)
	}
	m.forgetProvisionerUsername(removedToken)
	PurgeRefCachesForWorker(id)

	m.mu.Lock()
	delete(m.degraded, id)
	m.mu.Unlock()
	return nil
}

// TestBot re-validates a stored bot token and updates degraded status in the pool.
func (m *BotManager) TestBot(ctx context.Context, id string) (BotInfo, error) {
	if m.provisioner == nil {
		return BotInfo{}, fmt.Errorf("tg.bots.test: bot provisioner not configured")
	}
	m.storeMu.Lock()
	payload, err := m.store.Unseal()
	m.storeMu.Unlock()
	if err != nil {
		return BotInfo{}, fmt.Errorf("tg.bots.test: unseal: %w", err)
	}

	var target *secrets.BotCredential
	for i := range payload.BotTokens {
		if payload.BotTokens[i].ID == id {
			target = &payload.BotTokens[i]
			break
		}
	}
	if target == nil {
		return BotInfo{}, ErrWorkerNotFound
	}

	_, username, err := m.provisioner.ValidateBotToken(ctx, target.Token)
	if err == nil {
		if hp, ok := m.provisioner.(*HTTPBotProvisioner); ok && hp.StorageChannelID != nil {
			if chID := hp.StorageChannelID(ctx); chID > 0 {
				err = hp.CheckBotInChannel(ctx, target.Token, chID)
			}
		}
	}
	degraded := err != nil
	m.mu.Lock()
	m.degraded[id] = degraded
	m.mu.Unlock()
	if m.pool != nil {
		m.pool.MarkDegraded(id, degraded)
	}
	if err != nil {
		return BotInfo{ID: target.ID, Label: target.Label, Username: target.Username, Enabled: target.Enabled, Degraded: true}, fmt.Errorf("tg.bots.test: %w", err)
	}
	return BotInfo{ID: target.ID, Label: target.Label, Username: username, Enabled: target.Enabled, Degraded: false}, nil
}
