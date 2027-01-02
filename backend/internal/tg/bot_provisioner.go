package tg

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
)

const maxBotUsernamesCache = 64

// HTTPBotProvisioner validates Telegram Bot API tokens using /getMe with a bounded timeout.
type HTTPBotProvisioner struct {
	Client           *http.Client
	BaseURL          string
	UserClient       *UserClient
	MetaDB           *sql.DB
	StorageChannelID func(context.Context) int64
	LookupBotToken   func(botUserID int64) (string, bool)
	mu               sync.Mutex
	botUsernames     map[int64]string
}

func (p *HTTPBotProvisioner) recordUsername(id int64, username string) {
	if p == nil || id <= 0 || strings.TrimSpace(username) == "" {
		return
	}
	p.mu.Lock()
	if p.botUsernames == nil {
		p.botUsernames = make(map[int64]string)
	}
	if _, exists := p.botUsernames[id]; !exists && len(p.botUsernames) >= maxBotUsernamesCache {
		for k := range p.botUsernames {
			delete(p.botUsernames, k)
			break
		}
	}
	p.botUsernames[id] = strings.TrimPrefix(strings.TrimSpace(username), "@")
	p.mu.Unlock()
}

// ForgetUsername removes a cached bot username mapping when a bot is removed.
func (p *HTTPBotProvisioner) ForgetUsername(botUserID int64) {
	if p == nil || botUserID <= 0 {
		return
	}
	p.mu.Lock()
	delete(p.botUsernames, botUserID)
	p.mu.Unlock()
}

type getMeResp struct {
	OK          bool   `json:"ok"`
	Description string `json:"description"`
	Result      struct {
		ID       int64  `json:"id"`
		IsBot    bool   `json:"is_bot"`
		Username string `json:"username"`
	} `json:"result"`
}

// ValidateBotToken checks token format and calls Telegram Bot API getMe.
func (p *HTTPBotProvisioner) ValidateBotToken(ctx context.Context, rawToken string) (int64, string, error) {
	token := strings.TrimSpace(rawToken)
	parts := strings.SplitN(token, ":", 2)
	if len(parts) != 2 || len(parts[0]) < 5 || len(parts[1]) < 10 {
		return 0, "", fmt.Errorf("Invalid bot token format. Get a token from @BotFather.")
	}
	for _, ch := range parts[0] {
		if ch < '0' || ch > '9' {
			return 0, "", fmt.Errorf("Invalid bot token format. Get a token from @BotFather.")
		}
	}

	base := p.BaseURL
	if base == "" {
		base = "https://api.telegram.org"
	}
	client := p.Client
	if client == nil {
		client = &http.Client{Timeout: 8 * time.Second}
	}
	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, strings.TrimRight(base, "/")+"/bot"+token+"/getMe", nil)
	if err != nil {
		return 0, "", fmt.Errorf("tg.botProvisioner: build request: %w", sanitizeBotAPIError(err, token))
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, "", fmt.Errorf("tg.botProvisioner: could not reach Telegram API: %w", sanitizeBotAPIError(err, token))
	}
	defer func() { _ = resp.Body.Close() }()

	var out getMeResp
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return 0, "", fmt.Errorf("tg.botProvisioner: invalid response from Telegram API: %w", sanitizeBotAPIError(err, token))
	}
	if !out.OK || !out.Result.IsBot || out.Result.ID == 0 {
		msg := RedactBotTokens(out.Description)
		if msg == "" {
			msg = "Invalid bot token. Please check the token from @BotFather."
		}
		return 0, "", fmt.Errorf("%s", msg)
	}
	p.recordUsername(out.Result.ID, out.Result.Username)
	return out.Result.ID, out.Result.Username, nil
}

// CheckBotInChannel verifies the bot is an administrator or creator of -100<chID> via getChatMember.
func (p *HTTPBotProvisioner) CheckBotInChannel(ctx context.Context, rawToken string, chID int64) error {
	token := strings.TrimSpace(rawToken)
	if token == "" || chID <= 0 {
		return fmt.Errorf("tg.botProvisioner: bot token and storage channel ID are required")
	}
	base := p.BaseURL
	if base == "" {
		base = "https://api.telegram.org"
	}
	client := p.Client
	if client == nil {
		client = &http.Client{Timeout: 8 * time.Second}
	}
	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	urlStr := fmt.Sprintf("%s/bot%s/getChatMember?chat_id=-100%d&user_id=%s", strings.TrimRight(base, "/"), token, chID, strings.SplitN(token, ":", 2)[0])
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, urlStr, nil)
	if err != nil {
		return fmt.Errorf("tg.botProvisioner: getChatMember request: %w", sanitizeBotAPIError(err, token))
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("tg.botProvisioner: getChatMember failed: %w", sanitizeBotAPIError(err, token))
	}
	defer func() { _ = resp.Body.Close() }()
	var out struct {
		OK          bool   `json:"ok"`
		ErrorCode   int    `json:"error_code"`
		Description string `json:"description"`
		Result      struct {
			Status            string `json:"status"`
			CanPostMessages   bool   `json:"can_post_messages"`
			CanEditMessages   bool   `json:"can_edit_messages"`
			CanDeleteMessages bool   `json:"can_delete_messages"`
		} `json:"result"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return fmt.Errorf("tg.botProvisioner: getChatMember decode: %w", sanitizeBotAPIError(err, token))
	}
	if !out.OK {
		if desc := strings.TrimSpace(RedactBotTokens(out.Description)); desc != "" {
			if out.ErrorCode > 0 {
				return fmt.Errorf("tg.botProvisioner: getChatMember (%d): %s", out.ErrorCode, desc)
			}
			return fmt.Errorf("tg.botProvisioner: getChatMember: %s", desc)
		}
		if resp.StatusCode >= 400 {
			return fmt.Errorf("tg.botProvisioner: getChatMember failed (HTTP %d)", resp.StatusCode)
		}
		return fmt.Errorf("bot must be an administrator of the storage channel")
	}
	if out.Result.Status != "administrator" && out.Result.Status != "creator" {
		return fmt.Errorf("bot must be an administrator of the storage channel")
	}
	if out.Result.Status == "administrator" {
		var missing []string
		if !out.Result.CanPostMessages {
			missing = append(missing, "post messages")
		}
		if !out.Result.CanEditMessages {
			missing = append(missing, "edit messages")
		}
		if !out.Result.CanDeleteMessages {
			missing = append(missing, "delete messages")
		}
		if len(missing) > 0 {
			return fmt.Errorf("bot is missing required channel admin rights: %s", strings.Join(missing, ", "))
		}
	}
	return nil
}

// PromoteBotAdmin promotes the bot via ChannelsEditAdmin using the active UserClient.
// Fails closed if UserClient or storage channel is unavailable.
func (p *HTTPBotProvisioner) PromoteBotAdmin(ctx context.Context, botUserID int64, rights BotAdminRights) error {
	if p == nil || p.UserClient == nil {
		return fmt.Errorf("tg.botProvisioner: user client not configured for admin promotion")
	}
	if p.StorageChannelID == nil {
		return fmt.Errorf("tg.botProvisioner: storage channel resolver not configured")
	}
	chID := p.StorageChannelID(ctx)
	if chID <= 0 {
		return fmt.Errorf("tg.botProvisioner: storage channel not configured")
	}
	if botUserID <= 0 {
		return fmt.Errorf("tg.botProvisioner: invalid bot user id")
	}
	p.mu.Lock()
	username := p.botUsernames[botUserID]
	p.mu.Unlock()
	if username == "" && p.LookupBotToken != nil {
		if tok, ok := p.LookupBotToken(botUserID); ok && strings.TrimSpace(tok) != "" {
			if _, resolvedUser, vErr := p.ValidateBotToken(ctx, tok); vErr == nil && resolvedUser != "" {
				username = strings.TrimPrefix(strings.TrimSpace(resolvedUser), "@")
			}
		}
	}
	if username == "" {
		return fmt.Errorf("tg.botProvisioner: bot username unavailable for AccessHash resolution")
	}
	return p.UserClient.Run(ctx, func(runCtx context.Context, client *telegram.Client) error {
		ch, err := resolveInputChannelWithMeta(runCtx, client.API(), p.MetaDB, chID)
		if err != nil {
			return fmt.Errorf("tg.botProvisioner: resolve channel: %w", err)
		}
		resolved, rErr := client.API().ContactsResolveUsername(runCtx, &tg.ContactsResolveUsernameRequest{Username: username})
		if rErr != nil {
			return fmt.Errorf("tg.botProvisioner: resolve bot @%s: %w", username, rErr)
		}
		var botAccessHash int64
		found := false
		for _, uc := range resolved.Users {
			if u, ok := uc.(*tg.User); ok && u.ID == botUserID {
				botAccessHash = u.AccessHash
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("tg.botProvisioner: bot @%s (%d) not found in resolved users", username, botUserID)
		}
		_, err = client.API().ChannelsEditAdmin(runCtx, &tg.ChannelsEditAdminRequest{
			Channel: ch,
			UserID:  &tg.InputUser{UserID: botUserID, AccessHash: botAccessHash},
			AdminRights: tg.ChatAdminRights{
				PostMessages:   rights.PostMessages,
				EditMessages:   rights.EditMessages,
				DeleteMessages: rights.DeleteMessages,
				ManageTopics:   rights.ManageTopics,
				BanUsers:       rights.BanUsers,
			},
			Rank: "AeroDrive Bot",
		})
		if err != nil {
			return fmt.Errorf("tg.botProvisioner: ChannelsEditAdmin: %w", err)
		}
		return nil
	})
}
