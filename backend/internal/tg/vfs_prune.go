package tg

import (
	"context"
	"strings"
	"time"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

// PruneRemoteVFSSnapshots scans #VFS-Index-Backups and deletes old normal_vfs.db.zst
// and vault_vfs.vdb messages according to the GFS Time-Machine retention policy.
// vault_header.json and pinned/milestone snapshots are never deleted.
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
		var normalEntries, vaultEntries []vfs.SnapshotEntry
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
					lower := strings.ToLower(strings.TrimSpace(fa.FileName))
					if lower == "vault_header.json" {
						break
					}
					entry := vfs.SnapshotEntry{
						MsgID:     m.ID,
						FileName:  fa.FileName,
						Caption:   m.Message,
						CreatedAt: time.Unix(int64(m.Date), 0).UTC(),
					}
					if lower == "normal_vfs.db.zst" || strings.Contains(lower, "normal_vfs") {
						entry.Drive = "normal"
						normalEntries = append(normalEntries, entry)
					} else if lower == "vault_vfs.vdb" || strings.Contains(lower, "vault_vfs") {
						entry.Drive = "vault"
						vaultEntries = append(vaultEntries, entry)
					}
					break
				}
			}
		}
		policy := vfs.DefaultRetentionPolicy()
		if keepCount > 0 {
			policy.KeepLatest = keepCount
		}
		_, normalDel := vfs.SelectSnapshotsToDelete(normalEntries, policy)
		_, vaultDel := vfs.SelectSnapshotsToDelete(vaultEntries, policy)
		toDelete := append(normalDel, vaultDel...)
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
