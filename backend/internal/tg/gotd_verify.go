package tg

import (
	"context"
	"errors"

	"github.com/gotd/td/telegram"
)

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
		return true, activeID, resolvedTitle, "network_error"
	}
	if !found || left {
		return false, activeID, resolvedTitle, "channel_missing"
	}
	return true, activeID, resolvedTitle, ""
}
