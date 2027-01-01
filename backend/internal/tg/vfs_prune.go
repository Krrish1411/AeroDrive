package tg

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

// PruneRemoteVFSSnapshots scans #Normal-VFS-Backups or #Vault-VFS-Backups and deletes old
// snapshots according to the Daily/Weekly/Manual Time-Machine retention policy.
// Keeps the newest 2 vault_header.json copies and never deletes pinned/milestone snapshots.
func (b *GotdBlobStore) PruneRemoteVFSSnapshots(ctx context.Context, channelID int64, vfsTopicID int, drive string) (int, error) {
	if channelID <= 0 || vfsTopicID <= 0 {
		return 0, nil
	}
	if drive != "vault" {
		drive = "normal"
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
		msgs, rErr := fetchTopicDocumentsPaginated(runCtx, client.API(), peer, int64(vfsTopicID), 0)
		if rErr != nil {
			return rErr
		}
		var entries []vfs.SnapshotEntry
		var headerMsgIDs []int
		for _, mc := range msgs {
			m, ok := mc.(*tg.Message)
			if !ok {
				continue
			}
			doc := extractTGDocument(m)
			if doc == nil {
				continue
			}
			fname := strings.TrimSpace(extractDocFileName(doc))
			if strings.EqualFold(fname, "vault_header.json") {
				headerMsgIDs = append(headerMsgIDs, m.ID)
				continue
			}
			drv, tier, ok := vfs.ClassifySnapshotFilename(fname)
			if !ok || drv != drive {
				continue
			}
			entries = append(entries, vfs.SnapshotEntry{
				MsgID:     m.ID,
				Drive:     drv,
				Tier:      tier,
				FileName:  fname,
				Caption:   m.Message,
				CreatedAt: time.Unix(int64(m.Date), 0).UTC(),
			})
		}
		_, toDelete := vfs.SelectSnapshotsToDelete(entries, vfs.DefaultRetentionPolicy())
		if len(headerMsgIDs) > 2 {
			sort.Slice(headerMsgIDs, func(i, j int) bool { return headerMsgIDs[i] > headerMsgIDs[j] })
			toDelete = append(toDelete, headerMsgIDs[2:]...)
		}
		if len(toDelete) == 0 {
			return nil
		}
		const maxDeleteBatch = 100
		for start := 0; start < len(toDelete); start += maxDeleteBatch {
			end := min(start+maxDeleteBatch, len(toDelete))
			batch := toDelete[start:end]
			_, dErr := client.API().ChannelsDeleteMessages(runCtx, &tg.ChannelsDeleteMessagesRequest{
				Channel: &tg.InputChannel{ChannelID: peer.ChannelID, AccessHash: peer.AccessHash},
				ID:      batch,
			})
			if dErr != nil {
				return dErr
			}
			deleted += len(batch)
		}
		return nil
	}
	if b.userClient != nil {
		return deleted, b.userClient.Run(ctx, runFn)
	}
	c := b.newClient(apiID, apiHash)
	return deleted, c.Run(ctx, func(runCtx context.Context) error { return runFn(runCtx, c) })
}
