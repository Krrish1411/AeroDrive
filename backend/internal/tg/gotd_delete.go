package tg

import (
	"context"
	"fmt"

	"github.com/gotd/td/tg"
)

// DeleteMessages deletes one or more messages from the storage channel (or Saved Messages if channelID == 0).
func (b *GotdBlobStore) DeleteMessages(ctx context.Context, channelID int64, msgIDs []int) error {
	if len(msgIDs) == 0 {
		return nil
	}
	apiID, apiHash, err := b.sessionCreds()
	if err != nil {
		return fmt.Errorf("tg.gotd.deleteMessages: %w", err)
	}
	client := b.newClient(apiID, apiHash)
	runErr := client.Run(ctx, func(runCtx context.Context) error {
		if channelID != 0 {
			peer, pErr := resolveChannelInputPeer(runCtx, client.API(), channelID)
			if pErr != nil {
				return pErr
			}
			chPeer, ok := peer.(*tg.InputPeerChannel)
			if !ok {
				return fmt.Errorf("expected InputPeerChannel, got %T", peer)
			}
			_, dErr := client.API().ChannelsDeleteMessages(runCtx, &tg.ChannelsDeleteMessagesRequest{
				Channel: &tg.InputChannel{
					ChannelID:  chPeer.ChannelID,
					AccessHash: chPeer.AccessHash,
				},
				ID: msgIDs,
			})
			return dErr
		}
		_, dErr := client.API().MessagesDeleteMessages(runCtx, &tg.MessagesDeleteMessagesRequest{
			Revoke: true,
			ID:     msgIDs,
		})
		return dErr
	})
	if runErr != nil {
		return fmt.Errorf("tg.gotd.deleteMessages: %w", runErr)
	}
	return nil
}
