package tg

import (
	"context"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
)

// CheckLatestRemoteVFSMsgIDs fetches only message headers (0 file bytes) from #VFS-Index-Backups
// and returns the newest remote msgIDs for normal_vfs.db.zst and vault_vfs.vdb.
func (b *GotdBlobStore) CheckLatestRemoteVFSMsgIDs(ctx context.Context) (latestNormal int64, latestVault int64, err error) {
	chID := b.metaInt(ctx, MetaStorageChannelID)
	topicVFSID := b.metaInt(ctx, MetaTopicVFSID)
	if chID <= 0 || topicVFSID <= 0 {
		return 0, 0, nil
	}
	apiID, apiHash, err := b.sessionCreds()
	if err != nil {
		return 0, 0, err
	}
	runFn := func(runCtx context.Context, client *telegram.Client) error {
		peer, pErr := resolveChannelInputPeerWithMeta(runCtx, client.API(), b.metaDB, chID)
		if pErr != nil {
			return pErr
		}
		replies, rErr := client.API().MessagesGetReplies(runCtx, &tg.MessagesGetRepliesRequest{
			Peer:  peer,
			MsgID: int(topicVFSID),
			Limit: 10,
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
					id := int64(m.ID)
					if fa.FileName == "normal_vfs.db.zst" && id > latestNormal {
						latestNormal = id
					} else if fa.FileName == "vault_vfs.vdb" && id > latestVault {
						latestVault = id
					}
					break
				}
			}
		}
		return nil
	}
	if b.userClient != nil {
		return latestNormal, latestVault, b.userClient.Run(ctx, runFn)
	}
	c := b.newClient(apiID, apiHash)
	return latestNormal, latestVault, c.Run(ctx, func(runCtx context.Context) error { return runFn(runCtx, c) })
}
