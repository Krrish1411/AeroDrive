package tg

import (
	"context"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

// CheckLatestRemoteVFSMsgIDs fetches only message headers (0 file bytes) from
// #Normal-VFS-Backups and #Vault-VFS-Backups and returns the newest remote msgIDs.
func (b *GotdBlobStore) CheckLatestRemoteVFSMsgIDs(ctx context.Context) (latestNormal int64, latestVault int64, err error) {
	chID := b.metaInt(ctx, MetaStorageChannelID)
	normalTopicID := b.metaInt(ctx, MetaTopicNormalVFSID)
	vaultTopicID := b.metaInt(ctx, MetaTopicVaultVFSID)
	if chID <= 0 || (normalTopicID <= 0 && vaultTopicID <= 0) {
		return 0, 0, nil
	}
	apiID, apiHash, err := b.sessionCreds()
	if err != nil {
		return 0, 0, err
	}
	scanTopic := func(runCtx context.Context, client *telegram.Client, peer *tg.InputPeerChannel, topicID int64, wantDrive string) int64 {
		if topicID <= 0 {
			return 0
		}
		replies, rErr := client.API().MessagesGetReplies(runCtx, &tg.MessagesGetRepliesRequest{
			Peer:  peer,
			MsgID: int(topicID),
			Limit: 10,
		})
		if rErr != nil {
			return 0
		}
		var newest int64
		for _, mc := range extractTGMessageClasses(replies) {
			m, ok := mc.(*tg.Message)
			if !ok {
				continue
			}
			doc := extractTGDocument(m)
			if doc == nil {
				continue
			}
			if drv, _, ok := vfs.ClassifySnapshotFilename(extractDocFileName(doc)); ok && drv == wantDrive {
				if id := int64(m.ID); id > newest {
					newest = id
				}
			}
		}
		return newest
	}
	runFn := func(runCtx context.Context, client *telegram.Client) error {
		peer, pErr := resolveChannelInputPeerWithMeta(runCtx, client.API(), b.metaDB, chID)
		if pErr != nil {
			return pErr
		}
		latestNormal = scanTopic(runCtx, client, peer, normalTopicID, "normal")
		latestVault = scanTopic(runCtx, client, peer, vaultTopicID, "vault")
		return nil
	}
	if b.userClient != nil {
		return latestNormal, latestVault, b.userClient.Run(ctx, runFn)
	}
	c := b.newClient(apiID, apiHash)
	return latestNormal, latestVault, c.Run(ctx, func(runCtx context.Context) error { return runFn(runCtx, c) })
}
