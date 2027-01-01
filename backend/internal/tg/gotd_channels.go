package tg

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
	"github.com/krrish1411/aerodrive/backend/internal/secrets"
)

const MetaStorageChannelTitle = "storage_channel_title"

// StorageChannelSummary represents a Telegram supergroup/channel usable as an AeroDrive storage backend.
type StorageChannelSummary struct {
	ID          int64  `json:"id"`
	Title       string `json:"title"`
	IsForum     bool   `json:"is_forum"`
	IsAeroDrive bool   `json:"is_aerodrive"`
	IsActive    bool   `json:"is_active"`
}

// StorageChannelsResponse is returned by GET /api/v1/storage/channels.
type StorageChannelsResponse struct {
	ActiveChannelID    int64                   `json:"active_channel_id"`
	ActiveChannelTitle string                  `json:"active_channel_title"`
	SuggestedTitle     string                  `json:"suggested_title"`
	Channels           []StorageChannelSummary `json:"channels"`
}

// ChannelManager handles live Telegram channel discovery, creation, selection, and 6-topic provisioning.
type ChannelManager struct {
	store      *secrets.Store
	storeMu    *sync.Mutex
	meta       *SQLMetaStore
	db         *sql.DB
	userClient *UserClient
}

// SetUserClient attaches the shared serialized MTProto UserClient.
func (m *ChannelManager) SetUserClient(uc *UserClient) { m.userClient = uc }

func NewChannelManager(store *secrets.Store, storeMu *sync.Mutex, db *sql.DB) *ChannelManager {
	if storeMu == nil {
		storeMu = &sync.Mutex{}
	}
	return &ChannelManager{store: store, storeMu: storeMu, meta: NewSQLMetaStore(db), db: db}
}

func resetLocalVFSForNewChannel(ctx context.Context, db *sql.DB) error {
	if db == nil {
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	stmts := []string{
		`DELETE FROM node_props`,
		`DELETE FROM nodes WHERE id != 'root'`,
		`DELETE FROM blobs`,
		`DELETE FROM sync_deltas`,
		`DELETE FROM meta WHERE key IN ('last_vfs_msg_id_normal', 'last_vfs_msg_id_vault', 'last_weekly_snapshot_normal', 'last_weekly_snapshot_vault', 'last_pulled_vault_header_msg_id', 'last_pulled_normal_msg_id', 'last_pulled_vault_msg_id', 'rollback_epoch', 'dirty_normal', 'dirty_vault', 'dirty_vault_header', 'last_synced_node_count', 'has_ever_synced_non_empty')`,
	}
	for _, q := range stmts {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (m *ChannelManager) sessionCreds() (int, string, error) {
	if m.store == nil {
		return 0, "", fmt.Errorf("telegram session not configured")
	}
	m.storeMu.Lock()
	p, err := m.store.Unseal()
	m.storeMu.Unlock()
	if err != nil || p.APIID <= 0 || p.APIHash == "" || len(p.UserSessionBlob) == 0 {
		return 0, "", fmt.Errorf("telegram session not configured")
	}
	return p.APIID, p.APIHash, nil
}

func (m *ChannelManager) newClient(apiID int, apiHash string) *telegram.Client {
	return telegram.NewClient(apiID, apiHash, telegram.Options{
		SessionStorage: NewEncryptedSessionStorage(m.store, m.storeMu, ""),
		Device:         AeroDriveDeviceConfig(),
	})
}

func (m *ChannelManager) runWithClient(ctx context.Context, fn func(context.Context, *telegram.Client) error) error {
	if m.userClient != nil {
		return m.userClient.Run(ctx, fn)
	}
	apiID, apiHash, err := m.sessionCreds()
	if err != nil {
		return err
	}
	c := m.newClient(apiID, apiHash)
	return c.Run(ctx, func(runCtx context.Context) error { return fn(runCtx, c) })
}

func (m *ChannelManager) ActiveChannel(ctx context.Context) (int64, string) {
	var id int64
	var title string
	if raw, ok, err := m.meta.GetMeta(ctx, MetaStorageChannelID); err == nil && ok {
		id, _ = strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	}
	if t, ok, err := m.meta.GetMeta(ctx, MetaStorageChannelTitle); err == nil && ok {
		title = strings.TrimSpace(t)
	}
	return id, title
}

// ListChannels fetches owned/admin supergroups/channels from Telegram and suggests a default drive name.
func (m *ChannelManager) ListChannels(ctx context.Context) (StorageChannelsResponse, error) {
	activeID, activeTitle := m.ActiveChannel(ctx)
	out := StorageChannelsResponse{
		ActiveChannelID:    activeID,
		ActiveChannelTitle: activeTitle,
		SuggestedTitle:     StorageGroupTitle,
		Channels:           []StorageChannelSummary{},
	}

	runErr := m.runWithClient(ctx, func(runCtx context.Context, client *telegram.Client) error {
		if self, sErr := client.Self(runCtx); sErr == nil && self != nil {
			if self.Username != "" {
				out.SuggestedTitle = "AeroDrive — @" + self.Username
			} else if self.FirstName != "" {
				out.SuggestedTitle = "AeroDrive — " + self.FirstName
			}
		}

		var offsetDate, offsetID int
		var offsetPeer tg.InputPeerClass = &tg.InputPeerEmpty{}
		seen := make(map[int64]bool)
		for page := 0; page < 10; page++ {
			dialogs, dErr := client.API().MessagesGetDialogs(runCtx, &tg.MessagesGetDialogsRequest{
				OffsetDate: offsetDate,
				OffsetID:   offsetID,
				OffsetPeer: offsetPeer,
				Limit:      100,
			})
			if dErr != nil {
				return dErr
			}
			var chats []tg.ChatClass
			var users []tg.UserClass
			var msgs []tg.MessageClass
			var dlgList []tg.DialogClass
			switch d := dialogs.(type) {
			case *tg.MessagesDialogs:
				chats, users, msgs, dlgList = d.Chats, d.Users, d.Messages, d.Dialogs
			case *tg.MessagesDialogsSlice:
				chats, users, msgs, dlgList = d.Chats, d.Users, d.Messages, d.Dialogs
			}
			for _, c := range chats {
				ch, ok := c.(*tg.Channel)
				if !ok || ch.Left || seen[ch.ID] {
					continue
				}
				seen[ch.ID] = true
				if !ch.Creator && ch.AdminRights == (tg.ChatAdminRights{}) {
					continue
				}
				isAero := strings.Contains(strings.ToLower(ch.Title), "aerodrive")
				out.Channels = append(out.Channels, StorageChannelSummary{
					ID:          ch.ID,
					Title:       ch.Title,
					IsForum:     ch.Forum,
					IsAeroDrive: isAero,
					IsActive:    ch.ID == activeID,
				})
				if ch.ID == activeID && out.ActiveChannelTitle == "" {
					out.ActiveChannelTitle = ch.Title
				}
			}
			if len(dlgList) < 100 || len(msgs) == 0 {
				break
			}
			if lastMsg, ok := msgs[len(msgs)-1].(*tg.Message); ok {
				offsetDate = lastMsg.Date
				offsetID = lastMsg.ID
				offsetPeer = resolveDialogOffsetPeer(lastMsg.PeerID, chats, users)
			} else {
				break
			}
		}
		return nil
	})
	if runErr != nil {
		return out, fmt.Errorf("tg.channels.list: %w", runErr)
	}
	return out, nil
}

// CreateAndProvisionChannel creates a private forum supergroup and ensures all 6 AeroDrive topics exist.
func (m *ChannelManager) CreateAndProvisionChannel(ctx context.Context, title string) (StorageTopology, string, error) {
	cleanTitle := strings.TrimSpace(title)
	if cleanTitle == "" {
		cleanTitle = StorageGroupTitle
	}
	var topo StorageTopology
	runErr := m.runWithClient(ctx, func(runCtx context.Context, client *telegram.Client) error {
		updates, cErr := client.API().ChannelsCreateChannel(runCtx, &tg.ChannelsCreateChannelRequest{
			Megagroup: true,
			Forum:     true,
			Title:     cleanTitle,
			About:     StorageGroupAbout,
		})
		if cErr != nil {
			return wrapBootstrapErr("create channel", cErr)
		}
		ch := extractCreatedChannel(updates)
		if ch == nil {
			return fmt.Errorf("tg.channels.create: channel missing in Telegram response")
		}
		inputCh := &tg.InputChannel{ChannelID: ch.ID, AccessHash: ch.AccessHash}
		if !ch.Forum {
			if _, fErr := client.API().ChannelsToggleForum(runCtx, &tg.ChannelsToggleForumRequest{Channel: inputCh, Enabled: true}); fErr != nil && !strings.Contains(strings.ToUpper(fErr.Error()), "CHAT_NOT_MODIFIED") {
				return fmt.Errorf("tg.channels.create: toggle forum: %w", fErr)
			}
		}
		var pErr error
		topo, pErr = m.provisionTopicsOnChannel(runCtx, client.API(), inputCh, ch.Title)
		return pErr
	})
	if runErr != nil {
		return StorageTopology{}, "", runErr
	}
	return topo, cleanTitle, nil
}

// SelectAndProvisionChannel links an existing Telegram channel, enables forum topics if needed,
// creates any missing AeroDrive topics, and saves the active topology in meta.
func (m *ChannelManager) SelectAndProvisionChannel(ctx context.Context, channelID int64) (StorageTopology, string, error) {
	if channelID <= 0 {
		return StorageTopology{}, "", fmt.Errorf("tg.channels.select: invalid channel_id")
	}
	prevID, _ := m.ActiveChannel(ctx)
	var topo StorageTopology
	var title string
	runErr := m.runWithClient(ctx, func(runCtx context.Context, client *telegram.Client) error {
		var ch *tg.Channel
		var cErr error
		if prevID == channelID {
			if ah := m.storedChannelAccessHash(runCtx, channelID); ah != 0 {
				ch, cErr = resolveChannelDirect(runCtx, client.API(), channelID, ah)
			}
		}
		if ch == nil {
			ch, cErr = findChannelByID(runCtx, client.API(), channelID)
		}
		if cErr != nil {
			return cErr
		}
		title = ch.Title
		inputCh := &tg.InputChannel{ChannelID: ch.ID, AccessHash: ch.AccessHash}
		if !ch.Forum {
			if _, fErr := client.API().ChannelsToggleForum(runCtx, &tg.ChannelsToggleForumRequest{Channel: inputCh, Enabled: true}); fErr != nil && !strings.Contains(strings.ToUpper(fErr.Error()), "CHAT_NOT_MODIFIED") {
				return fmt.Errorf("tg.channels.select: toggle forum: %w", fErr)
			}
		}
		var pErr error
		topo, pErr = m.provisionTopicsOnChannel(runCtx, client.API(), inputCh, ch.Title)
		return pErr
	})
	if runErr != nil {
		return StorageTopology{}, "", runErr
	}
	if prevID != channelID {
		if rErr := resetLocalVFSForNewChannel(ctx, m.db); rErr != nil {
			return StorageTopology{}, "", fmt.Errorf("tg.channels.select: reset local vfs: %w", rErr)
		}
	}
	return topo, title, nil
}
