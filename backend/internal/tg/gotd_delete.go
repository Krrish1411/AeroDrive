package tg

import (
	"context"
	"fmt"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
)

const maxDeleteBatchSize = 100

// DeleteMessages deletes one or more messages from the storage channel (or Saved Messages if channelID == 0)
// in <=100-ID chunks with FloodWait retry. Blob messages are not pinned so no unpin RPCs are issued.
func (b *GotdBlobStore) DeleteMessages(ctx context.Context, channelID int64, msgIDs []int) error {
	if len(msgIDs) == 0 {
		return nil
	}
	runErr := b.runWithUserClient(ctx, func(runCtx context.Context, client *telegram.Client) error {
		if channelID != 0 {
			ch, pErr := resolveInputChannelWithMeta(runCtx, client.API(), b.metaDB, channelID)
			if pErr != nil {
				return pErr
			}
			for i := 0; i < len(msgIDs); i += maxDeleteBatchSize {
				if b.commitQueue != nil {
					if err := b.commitQueue.Acquire(runCtx); err != nil {
						return err
					}
				}
				end := min(len(msgIDs), i+maxDeleteBatchSize)
				batch := msgIDs[i:end]
				if err := withFloodWaitRetry(runCtx, func() error {
					_, dErr := client.API().ChannelsDeleteMessages(runCtx, &tg.ChannelsDeleteMessagesRequest{
						Channel: ch,
						ID:      batch,
					})
					return dErr
				}); err != nil {
					return err
				}
			}
			return nil
		}
		for i := 0; i < len(msgIDs); i += maxDeleteBatchSize {
			if b.commitQueue != nil {
				if err := b.commitQueue.Acquire(runCtx); err != nil {
					return err
				}
			}
			end := min(len(msgIDs), i+maxDeleteBatchSize)
			batch := msgIDs[i:end]
			if err := withFloodWaitRetry(runCtx, func() error {
				_, dErr := client.API().MessagesDeleteMessages(runCtx, &tg.MessagesDeleteMessagesRequest{
					Revoke: true,
					ID:     batch,
				})
				return dErr
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if runErr != nil {
		return fmt.Errorf("tg.gotd.deleteMessages: %w", runErr)
	}
	return nil
}
