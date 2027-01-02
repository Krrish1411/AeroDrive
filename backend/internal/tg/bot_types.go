package tg

import (
	"context"
	"errors"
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
