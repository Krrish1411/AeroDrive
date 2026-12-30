package tg

import (
	"context"
	"errors"
	"strings"

	"github.com/gotd/td/telegram"
)

func isChannelGoneErr(err error) bool {
	if err == nil {
		return false
	}
	u := strings.ToUpper(err.Error())
	for _, tok := range []string{
		"CHANNEL_INVALID",
		"CHANNEL_PRIVATE",
		"CHANNEL_PUBLIC_GROUP_NA",
		"CHAT_ID_INVALID",
		"PEER_ID_INVALID",
		"CHANNEL_MISSING",
	} {
		if strings.Contains(u, tok) {
			return true
		}
	}
	return strings.Contains(strings.ToLower(err.Error()), "not found")
}

// VerifyActiveChannel checks whether the linked Telegram storage channel still exists
// and the user has not left it. Network errors return exists=true so flaky connections
// never falsely lock users out.
func (m *ChannelManager) VerifyActiveChannel(ctx context.Context) (exists bool, channelID int64, title string, reason string) {
	activeID, activeTitle := m.ActiveChannel(ctx)
	if activeID <= 0 {
		return false, 0, "", "not_configured"
	}
	found := false
	left := false
	resolvedTitle := activeTitle
	runErr := m.runWithClient(ctx, func(runCtx context.Context, client *telegram.Client) error {
		ch, cErr := findChannelByID(runCtx, client.API(), activeID)
		if cErr != nil {
			return cErr
		}
		found = true
		left = ch.Left
		if ch.Title != "" {
			resolvedTitle = ch.Title
		}
		return nil
	})
	if runErr != nil {
		if errors.Is(runErr, ErrSessionExpired) || IsSessionRevokedErr(runErr) {
			return false, activeID, resolvedTitle, "session_expired"
		}
		if isChannelGoneErr(runErr) {
			return false, activeID, resolvedTitle, "channel_missing"
		}
		return true, activeID, resolvedTitle, "network_error"
	}
	if !found || left {
		return false, activeID, resolvedTitle, "channel_missing"
	}
	return true, activeID, resolvedTitle, ""
}
