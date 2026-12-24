package tg

import (
	"context"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
)

// PruneRemoteVFSSnapshots scans #VFS-Index-Backups and deletes old normal_vfs.db.zst
// and vault_vfs.vdb messages beyond keepCount (default 3) directly on Telegram.
func (b *GotdBlobStore) PruneRemoteVFSSnapshots(ctx context.Context, channelID int64, vfsTopicID int, keepCount int) (int, error) {
	if channelID <= 0 || vfsTopicID <= 0 {
		return 0, nil
	}
	if keepCount <= 0 {
		keepCount = 3
	}
	apiID, apiHash, err := b.sessionCreds()
	if err != nil {
		return 0, err
	}
	var deleted int
	runFn := func(runCtx context.Context, client *telegram.Client) error {
		peer, pErr := resolveChannelInputPeerWithMeta(runCtx, client.API(), b.metaDB, channelID)
		if pErr != nil {
			return pErr
		}
		replies, rErr := client.API().MessagesGetReplies(runCtx, &tg.MessagesGetRepliesRequest{
			Peer:  peer,
			MsgID: vfsTopicID,
			Limit: 100,
		})
		if rErr != nil {
			return rErr
		}
		var msgs []tg.MessageClass
		switch rr := replies.(type) {
		case *tg.MessagesChannelMessages:
			msgs = rr.Messages
		case *tg.MessagesMessages:
			msgs = rr.Messages
		case *tg.MessagesMessagesSlice:
			msgs = rr.Messages
		}
		var normalIDs, vaultIDs []int
		for _, mc := range msgs {
			m, ok := mc.(*tg.Message)
			if !ok || m.Media == nil {
				continue
			}
			md, ok := m.Media.(*tg.MessageMediaDocument)
			if !ok || md.Document == nil {
				continue
			}
			doc, ok := md.Document.(*tg.Document)
			if !ok {
				continue
			}
			for _, attr := range doc.Attributes {
				if fa, ok := attr.(*tg.DocumentAttributeFilename); ok {
					switch fa.FileName {
					case "normal_vfs.db.zst":
						normalIDs = append(normalIDs, m.ID)
					case "vault_vfs.vdb":
						vaultIDs = append(vaultIDs, m.ID)
					}
					break
				}
			}
		}
		var toDelete []int
		if len(normalIDs) > keepCount {
			toDelete = append(toDelete, normalIDs[keepCount:]...)
		}
		if len(vaultIDs) > keepCount {
			toDelete = append(toDelete, vaultIDs[keepCount:]...)
		}
		if len(toDelete) == 0 {
			return nil
		}
		_, dErr := client.API().ChannelsDeleteMessages(runCtx, &tg.ChannelsDeleteMessagesRequest{
			Channel: &tg.InputChannel{ChannelID: peer.ChannelID, AccessHash: peer.AccessHash},
			ID:      toDelete,
		})
		if dErr == nil {
			deleted = len(toDelete)
		}
		return dErr
	}
	if b.userClient != nil {
		return deleted, b.userClient.Run(ctx, runFn)
	}
	c := b.newClient(apiID, apiHash)
	return deleted, c.Run(ctx, func(runCtx context.Context) error { return runFn(runCtx, c) })
}
