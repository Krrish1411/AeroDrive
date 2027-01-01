package tg

import (
	"errors"
	"fmt"
	"strings"

	"github.com/krrish1411/aerodrive/backend/internal/secrets"
)

func (m *BotManager) checkBotCapAndDup(token, username string) error {
	m.storeMu.Lock()
	payload, err := m.store.Unseal()
	m.storeMu.Unlock()
	if err != nil && !errors.Is(err, secrets.ErrNotFound) {
		return fmt.Errorf("tg.bots.add: unseal: %w", err)
	}
	return validateBotPayload(payload.BotTokens, token, username)
}

func validateBotPayload(existing []secrets.BotCredential, token, username string) error {
	if len(existing) >= MaxBotWorkers {
		return fmt.Errorf("tg.bots.add: %w", ErrMaxBotsReached)
	}
	botPrefix := strings.SplitN(token, ":", 2)[0]
	for _, b := range existing {
		if strings.TrimSpace(b.Token) == token ||
			(username != "" && strings.EqualFold(b.Username, username)) ||
			(botPrefix != "" && strings.SplitN(strings.TrimSpace(b.Token), ":", 2)[0] == botPrefix) {
			return fmt.Errorf("tg.bots.add: %w", ErrDuplicateBot)
		}
	}
	return nil
}
