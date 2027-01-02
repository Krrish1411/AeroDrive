package tg

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const (
	StorageGroupTitle = "AeroDrive Storage"
	StorageGroupAbout = "Managed by AeroDrive v2 — Do not delete messages manually"

	TopicNormalName      = "#Normal-Drive"
	TopicVaultName       = "#Encrypted-Vault"
	TopicNormalVFSName   = "#Normal-VFS-Backups"
	TopicVaultVFSName    = "#Vault-VFS-Backups"
	TopicThumbsName      = "#Thumbnails"
	TopicVaultThumbsName = "#Vault-Thumbnails"

	MetaStorageChannelID   = "storage_channel_id"
	MetaTopicNormalID      = "topic_normal_id"
	MetaTopicVaultID       = "topic_vault_id"
	MetaTopicNormalVFSID   = "topic_normal_vfs_id"
	MetaTopicVaultVFSID    = "topic_vault_vfs_id"
	MetaTopicThumbsID      = "topic_thumbs_id"
	MetaTopicVaultThumbsID = "topic_vault_thumbs_id"
)

var (
	ErrChannelsTooMuch = errors.New("telegram account reached maximum channel limit (CHANNELS_TOO_MUCH)")
)

// StorageTopology holds permanent Telegram IDs for the AeroDrive supergroup and its 6 topics.
// access_hash is excluded from this DTO; user-session storage_channel_access_hash is cached
// separately and cleared on logout/channel switch.
type StorageTopology struct {
	ChannelID          int64 `json:"storage_channel_id"`
	NormalTopicID      int   `json:"topic_normal_id"`
	VaultTopicID       int   `json:"topic_vault_id"`
	NormalVFSTopicID   int   `json:"topic_normal_vfs_id"`
	VaultVFSTopicID    int   `json:"topic_vault_vfs_id"`
	ThumbsTopicID      int   `json:"topic_thumbs_id"`
	VaultThumbsTopicID int   `json:"topic_vault_thumbs_id"`
}

// MetaStore persists permanent topology metadata in normal_vfs.db.
type MetaStore interface {
	GetMeta(ctx context.Context, key string) (string, bool, error)
	SetMeta(ctx context.Context, key, value string) error
	SetMetaBatch(ctx context.Context, kv map[string]string) error
}

// BootstrapAPI abstracts the Telegram forum supergroup discovery and provisioning RPCs.
type BootstrapAPI interface {
	FindExistingGroup(ctx context.Context, title string) (channelID int64, found bool, err error)
	CreateForumGroup(ctx context.Context, title, about string) (channelID int64, err error)
	ListTopics(ctx context.Context, channelID int64) (map[string]int, error)
	CreateTopic(ctx context.Context, channelID int64, title string) (topicID int, err error)
}

// SQLMetaStore implements MetaStore on top of normal_vfs.db's meta table.
type SQLMetaStore struct {
	db *sql.DB
}

// NewSQLMetaStore wraps db's meta table as a MetaStore.
func NewSQLMetaStore(db *sql.DB) *SQLMetaStore {
	return &SQLMetaStore{db: db}
}

func (s *SQLMetaStore) GetMeta(ctx context.Context, key string) (string, bool, error) {
	var val string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, key).Scan(&val)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("tg.meta.get %s: %w", key, err)
	}
	return val, true, nil
}

func (s *SQLMetaStore) SetMeta(ctx context.Context, key, value string) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO meta (key, value) VALUES (?, ?)
ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	if err != nil {
		return fmt.Errorf("tg.meta.set %s: %w", key, err)
	}
	return nil
}

func (s *SQLMetaStore) SetMetaBatch(ctx context.Context, kv map[string]string) error {
	if len(kv) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("tg.meta.setBatch begin: %w", err)
	}
	for k, v := range kv {
		if _, err := tx.ExecContext(ctx, `
INSERT INTO meta (key, value) VALUES (?, ?)
ON CONFLICT(key) DO UPDATE SET value = excluded.value`, k, v); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("tg.meta.setBatch %s: %w", k, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("tg.meta.setBatch commit: %w", err)
	}
	return nil
}

// EnsureStorageGroup idempotently discovers or creates the private forum supergroup
// and ensures all 6 AeroDrive topics exist, persisting only permanent IDs in meta.
func EnsureStorageGroup(ctx context.Context, api BootstrapAPI, meta MetaStore) (StorageTopology, error) {
	topo, complete := loadTopologyFromMeta(ctx, meta)
	if complete {
		return topo, nil
	}

	if topo.ChannelID <= 0 {
		chID, found, err := api.FindExistingGroup(ctx, StorageGroupTitle)
		if err != nil {
			return StorageTopology{}, wrapBootstrapErr("find existing group", err)
		}
		if !found {
			chID, err = api.CreateForumGroup(ctx, StorageGroupTitle, StorageGroupAbout)
			if err != nil {
				return StorageTopology{}, wrapBootstrapErr("create forum group", err)
			}
		}
		topo.ChannelID = chID
		if err := meta.SetMeta(ctx, MetaStorageChannelID, strconv.FormatInt(chID, 10)); err != nil {
			return StorageTopology{}, fmt.Errorf("tg.bootstrap: persist channel id: %w", err)
		}
	}

	existingTopics, err := api.ListTopics(ctx, topo.ChannelID)
	if err != nil {
		return StorageTopology{}, wrapBootstrapErr("list topics", err)
	}

	required := []struct {
		name string
		key  string
		dest *int
	}{
		{TopicNormalName, MetaTopicNormalID, &topo.NormalTopicID},
		{TopicVaultName, MetaTopicVaultID, &topo.VaultTopicID},
		{TopicNormalVFSName, MetaTopicNormalVFSID, &topo.NormalVFSTopicID},
		{TopicVaultVFSName, MetaTopicVaultVFSID, &topo.VaultVFSTopicID},
		{TopicThumbsName, MetaTopicThumbsID, &topo.ThumbsTopicID},
		{TopicVaultThumbsName, MetaTopicVaultThumbsID, &topo.VaultThumbsTopicID},
	}

	for _, req := range required {
		if *req.dest > 0 {
			continue
		}
		if id, ok := existingTopics[req.name]; ok && id > 0 {
			*req.dest = id
		} else {
			id, err := api.CreateTopic(ctx, topo.ChannelID, req.name)
			if err != nil {
				return StorageTopology{}, wrapBootstrapErr("create topic "+req.name, err)
			}
			*req.dest = id
		}
		if err := meta.SetMeta(ctx, req.key, strconv.Itoa(*req.dest)); err != nil {
			return StorageTopology{}, fmt.Errorf("tg.bootstrap: persist %s: %w", req.key, err)
		}
	}

	return topo, nil
}

func loadTopologyFromMeta(ctx context.Context, meta MetaStore) (StorageTopology, bool) {
	var topo StorageTopology
	if v, ok, err := meta.GetMeta(ctx, MetaStorageChannelID); err == nil && ok {
		topo.ChannelID, _ = strconv.ParseInt(v, 10, 64)
	}
	if v, ok, err := meta.GetMeta(ctx, MetaTopicNormalID); err == nil && ok {
		topo.NormalTopicID, _ = strconv.Atoi(v)
	}
	if v, ok, err := meta.GetMeta(ctx, MetaTopicVaultID); err == nil && ok {
		topo.VaultTopicID, _ = strconv.Atoi(v)
	}
	if v, ok, err := meta.GetMeta(ctx, MetaTopicNormalVFSID); err == nil && ok {
		topo.NormalVFSTopicID, _ = strconv.Atoi(v)
	}
	if v, ok, err := meta.GetMeta(ctx, MetaTopicVaultVFSID); err == nil && ok {
		topo.VaultVFSTopicID, _ = strconv.Atoi(v)
	}
	if v, ok, err := meta.GetMeta(ctx, MetaTopicThumbsID); err == nil && ok {
		topo.ThumbsTopicID, _ = strconv.Atoi(v)
	}
	if v, ok, err := meta.GetMeta(ctx, MetaTopicVaultThumbsID); err == nil && ok {
		topo.VaultThumbsTopicID, _ = strconv.Atoi(v)
	}
	complete := topo.ChannelID > 0 &&
		topo.NormalTopicID > 0 &&
		topo.VaultTopicID > 0 &&
		topo.NormalVFSTopicID > 0 &&
		topo.VaultVFSTopicID > 0 &&
		topo.ThumbsTopicID > 0 &&
		topo.VaultThumbsTopicID > 0
	return topo, complete
}

func wrapBootstrapErr(op string, err error) error {
	if strings.Contains(strings.ToUpper(err.Error()), "CHANNELS_TOO_MUCH") {
		return fmt.Errorf("tg.bootstrap.%s: %w", op, ErrChannelsTooMuch)
	}
	return fmt.Errorf("tg.bootstrap.%s: %w", op, err)
}
