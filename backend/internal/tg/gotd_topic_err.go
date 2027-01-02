package tg

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// ErrTopicUnavailable indicates a Telegram forum topic was deleted or closed and must be re-provisioned.
var ErrTopicUnavailable = errors.New("ERR_TOPIC_UNAVAILABLE")

func (b *GotdBlobStore) handleTopicError(ctx context.Context, topicKey string, err error) error {
	if err == nil {
		return nil
	}
	u := strings.ToUpper(err.Error())
	if !strings.Contains(u, "TOPIC_DELETED") && !strings.Contains(u, "TOPIC_CLOSED") {
		return err
	}
	if b != nil && b.metaDB != nil && topicKey != "" {
		_, _ = b.metaDB.ExecContext(ctx, `DELETE FROM meta WHERE key = ?`, topicKey)
	}
	return fmt.Errorf("%w: topic %q cleared for re-provisioning: %v", ErrTopicUnavailable, topicKey, err)
}
