package tg

import (
	"context"
)

// VerifyActiveChannel checks whether the linked Telegram storage channel still exists
// and the user has not left it. Network errors return exists=true so flaky connections
// never falsely lock users out.
func (m *ChannelManager) VerifyActiveChannel(ctx context.Context) (exists bool, channelID int64, title string, reason string) {
	activeID, activeTitle := m.ActiveChannel(ctx)
	if activeID <= 0 {
		return false, 0, "", "not_configured"
	}
	apiID, apiHash, err := m.sessionCreds()
	if err != nil {
		return true, activeID, activeTitle, "no_session"
	}
	found := false
	left := false
	resolvedTitle := activeTitle
	client := m.newClient(apiID, apiHash)
	runErr := client.Run(ctx, func(runCtx context.Context) error {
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
		return true, activeID, resolvedTitle, "network_error"
	}
	if !found || left {
		return false, activeID, resolvedTitle, "channel_missing"
	}
	return true, activeID, resolvedTitle, ""
}
