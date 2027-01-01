package tg

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
)

func isChannelGoneErr(err error) bool {
	if err == nil || errors.Is(err, ErrDialogScanTruncated) {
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
	return false
}

func (m *ChannelManager) storedChannelAccessHash(ctx context.Context, channelID int64) int64 {
	if v, ok := channelHashCache.Load(channelHashCacheKey("user", channelID)); ok {
		if h, ok2 := v.(int64); ok2 && h != 0 {
			return h
		}
	}
	if m.meta != nil {
		if raw, ok, err := m.meta.GetMeta(ctx, "storage_channel_access_hash"); err == nil && ok {
			if h, pErr := strconv.ParseInt(strings.TrimSpace(raw), 10, 64); pErr == nil && h != 0 {
				return h
			}
		}
	}
	return 0
}

// VerifyActiveChannel checks whether the linked Telegram storage channel still exists
// and the user has not left it. Network errors return exists=true so flaky connections
// never falsely lock users out.
func (m *ChannelManager) VerifyActiveChannel(ctx context.Context) (exists bool, channelID int64, title string, reason string) {
	activeID, activeTitle := m.ActiveChannel(ctx)
	if activeID <= 0 {
		return false, 0, "", "not_configured"
	}
	accessHash := m.storedChannelAccessHash(ctx, activeID)
	found := false
	left := false
	resolvedTitle := activeTitle
	runErr := m.runWithClient(ctx, func(runCtx context.Context, client *telegram.Client) error {
		var ch *tg.Channel
		var cErr error
		if accessHash != 0 {
			ch, cErr = resolveChannelDirect(runCtx, client.API(), activeID, accessHash)
			if cErr != nil && !isChannelGoneErr(cErr) {
				ch, cErr = findChannelByID(runCtx, client.API(), activeID)
			}
		} else {
			ch, cErr = findChannelByID(runCtx, client.API(), activeID)
		}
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
		if errors.Is(runErr, ErrDialogScanTruncated) {
			return true, activeID, resolvedTitle, "scan_truncated"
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
