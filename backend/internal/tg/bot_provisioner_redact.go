package tg

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
)

var botTokenURLRe = regexp.MustCompile(`bot\d{5,}:[A-Za-z0-9_-]+`)

// RedactBotTokens strips Telegram BotFather tokens from arbitrary error/log strings.
func RedactBotTokens(s string) string {
	return botTokenURLRe.ReplaceAllString(s, "bot[REDACTED]")
}

// sanitizeBotAPIError removes *url.Error URLs and raw bot tokens from HTTP client errors.
func sanitizeBotAPIError(err error, token string) error {
	if err == nil {
		return nil
	}
	var msg string
	var ue *url.Error
	if errors.As(err, &ue) && ue.Err != nil {
		msg = ue.Err.Error()
	} else {
		msg = err.Error()
	}
	if tok := strings.TrimSpace(token); tok != "" {
		msg = strings.ReplaceAll(msg, tok, "[REDACTED]")
	}
	msg = RedactBotTokens(msg)
	return errors.New(msg)
}
