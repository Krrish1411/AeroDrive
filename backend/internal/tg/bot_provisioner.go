package tg

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// HTTPBotProvisioner validates Telegram Bot API tokens using /getMe with a bounded timeout.
type HTTPBotProvisioner struct {
	Client  *http.Client
	BaseURL string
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
		return 0, "", fmt.Errorf("tg.botProvisioner: build request: %w", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, "", fmt.Errorf("tg.botProvisioner: could not reach Telegram API: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	var out getMeResp
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return 0, "", fmt.Errorf("tg.botProvisioner: invalid response from Telegram API: %w", err)
	}
	if !out.OK || !out.Result.IsBot || out.Result.ID == 0 {
		msg := out.Description
		if msg == "" {
			msg = "Invalid bot token. Please check the token from @BotFather."
		}
		return 0, "", fmt.Errorf("%s", msg)
	}
	return out.Result.ID, out.Result.Username, nil
}

// PromoteBotAdmin is a no-op placeholder when bots are added via HTTP token validation.
// Group admin promotion is performed by the user's MTProto session if configured.
func (p *HTTPBotProvisioner) PromoteBotAdmin(_ context.Context, _ int64, _ BotAdminRights) error {
	return nil
}
