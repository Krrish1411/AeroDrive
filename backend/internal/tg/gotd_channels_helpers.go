package tg

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/gotd/td/tg"
)

// ErrDialogScanTruncated is returned when dialog pagination stops before locating a channel.
var ErrDialogScanTruncated = errors.New("dialog scan truncated before finding channel")

func (m *ChannelManager) provisionTopicsOnChannel(
	ctx context.Context,
	api *tg.Client,
	inputCh *tg.InputChannel,
	title string,
) (StorageTopology, error) {
	topo := StorageTopology{ChannelID: inputCh.ChannelID}
	existing := map[string]int{}

	peer := &tg.InputPeerChannel{ChannelID: inputCh.ChannelID, AccessHash: inputCh.AccessHash}
	var offsetDate, offsetID, offsetTopic int
	for page := 0; page < 10; page++ {
		var res *tg.MessagesForumTopics
		err := withFloodWaitRetry(ctx, func() error {
			var e error
			res, e = api.MessagesGetForumTopics(ctx, &tg.MessagesGetForumTopicsRequest{
				Peer:        peer,
				OffsetDate:  offsetDate,
				OffsetID:    offsetID,
				OffsetTopic: offsetTopic,
				Limit:       100,
			})
			return e
		})
		if err != nil {
			return StorageTopology{}, fmt.Errorf("tg.provisionTopics: list forum topics: %w", err)
		}
		if res == nil || len(res.Topics) == 0 {
			break
		}
		for _, tc := range res.Topics {
			if ft, ok := tc.(*tg.ForumTopic); ok {
				existing[ft.Title] = ft.ID
			}
		}
		if len(res.Topics) < 100 {
			break
		}
		if last, ok := res.Topics[len(res.Topics)-1].(*tg.ForumTopic); ok {
			offsetTopic = last.ID
			offsetID = last.TopMessage
			offsetDate = last.Date
		} else {
			break
		}
	}

	required := []struct {
		name string
		key  string
		dest *int
	}{
		{TopicNormalName, MetaTopicNormalID, &topo.NormalTopicID},
		{TopicVaultName, MetaTopicVaultID, &topo.VaultTopicID},
		{TopicNormalVFSName, MetaTopicNormalVFSID, &topo.NormalVFSTopicID},
		{TopicVaultVFSName, MetaTopicVaultVFSID, &topo.VaultVFSTopicID},
		{TopicThumbsName, MetaTopicThumbsID, &topo.ThumbsTopicID},
		{TopicVaultThumbsName, MetaTopicVaultThumbsID, &topo.VaultThumbsTopicID},
	}

	for _, req := range required {
		if id, ok := existing[req.name]; ok && id > 0 {
			*req.dest = id
		} else {
			var upd tg.UpdatesClass
			cErr := withFloodWaitRetry(ctx, func() error {
				var e error
				upd, e = api.MessagesCreateForumTopic(ctx, &tg.MessagesCreateForumTopicRequest{
					Peer:     peer,
					Title:    req.name,
					RandomID: randomInt64(),
				})
				return e
			})
			if cErr != nil {
				return StorageTopology{}, fmt.Errorf("tg.provisionTopics: create topic %q: %w", req.name, cErr)
			}
			msgID := int(extractSentMsgID(upd))
			if msgID <= 0 {
				return StorageTopology{}, fmt.Errorf("tg.provisionTopics: create topic %q: missing message id in response", req.name)
			}
			*req.dest = msgID
		}
	}
	batch := make(map[string]string, len(required)+3)
	for _, req := range required {
		batch[req.key] = strconv.Itoa(*req.dest)
	}
	batch[MetaStorageChannelID] = strconv.FormatInt(inputCh.ChannelID, 10)
	batch["storage_channel_access_hash"] = strconv.FormatInt(inputCh.AccessHash, 10)
	batch[MetaStorageChannelTitle] = title
	prevID, _ := m.ActiveChannel(ctx)
	if m.db != nil && prevID != inputCh.ChannelID {
		tx, txErr := m.db.BeginTx(ctx, nil)
		if txErr != nil {
			return StorageTopology{}, fmt.Errorf("tg.provisionTopics: begin atomic switch tx: %w", txErr)
		}
		defer func() { _ = tx.Rollback() }()
		for _, q := range []string{
			`DELETE FROM node_props`,
			`DELETE FROM nodes WHERE id != 'root'`,
			`DELETE FROM blobs`,
			`DELETE FROM sync_deltas`,
			`DELETE FROM meta WHERE key IN ('last_vfs_msg_id_normal', 'last_vfs_msg_id_vault', 'last_weekly_snapshot_normal', 'last_weekly_snapshot_vault', 'last_pulled_vault_header_msg_id', 'last_pulled_normal_msg_id', 'last_pulled_vault_msg_id', 'rollback_epoch', 'dirty_normal', 'dirty_vault', 'dirty_vault_header', 'last_synced_node_count', 'has_ever_synced_non_empty')`,
		} {
			if _, eErr := tx.ExecContext(ctx, q); eErr != nil {
				return StorageTopology{}, fmt.Errorf("tg.provisionTopics: reset local vfs: %w", eErr)
			}
		}
		for k, v := range batch {
			if _, eErr := tx.ExecContext(ctx, `INSERT OR REPLACE INTO meta (key, value) VALUES (?, ?)`, k, v); eErr != nil {
				return StorageTopology{}, fmt.Errorf("tg.provisionTopics: set meta %s: %w", k, eErr)
			}
		}
		if cErr := tx.Commit(); cErr != nil {
			return StorageTopology{}, fmt.Errorf("tg.provisionTopics: commit topology switch: %w", cErr)
		}
	} else if sErr := m.meta.SetMetaBatch(ctx, batch); sErr != nil {
		return StorageTopology{}, fmt.Errorf("tg.provisionTopics: persist topology batch: %w", sErr)
	}
	CacheChannelAccessHash(inputCh.ChannelID, inputCh.AccessHash)
	return topo, nil
}

func resolveChannelDirect(ctx context.Context, api *tg.Client, channelID, accessHash int64) (*tg.Channel, error) {
	if channelID <= 0 || accessHash == 0 {
		return nil, fmt.Errorf("tg.resolveChannelDirect: invalid channel ref %d", channelID)
	}
	chats, err := api.ChannelsGetChannels(ctx, []tg.InputChannelClass{
		&tg.InputChannel{ChannelID: channelID, AccessHash: accessHash},
	})
	if err != nil {
		return nil, err
	}
	var list []tg.ChatClass
	switch v := chats.(type) {
	case *tg.MessagesChats:
		list = v.Chats
	case *tg.MessagesChatsSlice:
		list = v.Chats
	}
	for _, c := range list {
		if ch, ok := c.(*tg.Channel); ok && ch.ID == channelID {
			return ch, nil
		}
	}
	return nil, fmt.Errorf("CHANNEL_MISSING: channel %d absent from getChannels response", channelID)
}

func dialogMessageOffset(mc tg.MessageClass) (date, id int, peerID tg.PeerClass, ok bool) {
	switch m := mc.(type) {
	case *tg.Message:
		return m.Date, m.ID, m.PeerID, true
	case *tg.MessageService:
		return m.Date, m.ID, m.PeerID, true
	default:
		return 0, 0, nil, false
	}
}

func findChannelByID(ctx context.Context, api *tg.Client, channelID int64) (*tg.Channel, error) {
	var offsetDate, offsetID int
	var offsetPeer tg.InputPeerClass = &tg.InputPeerEmpty{}
	const maxPages = 20
	for page := 0; page < maxPages; page++ {
		dialogs, err := api.MessagesGetDialogs(ctx, &tg.MessagesGetDialogsRequest{
			OffsetDate: offsetDate,
			OffsetID:   offsetID,
			OffsetPeer: offsetPeer,
			Limit:      100,
		})
		if err != nil {
			return nil, err
		}
		var chats []tg.ChatClass
		var users []tg.UserClass
		var msgs []tg.MessageClass
		var ds []tg.DialogClass
		switch d := dialogs.(type) {
		case *tg.MessagesDialogs:
			chats, users, msgs, ds = d.Chats, d.Users, d.Messages, d.Dialogs
		case *tg.MessagesDialogsSlice:
			chats, users, msgs, ds = d.Chats, d.Users, d.Messages, d.Dialogs
		}
		for _, c := range chats {
			if ch, ok := c.(*tg.Channel); ok && ch.ID == channelID {
				return ch, nil
			}
		}
		if len(ds) < 100 || len(msgs) == 0 {
			return nil, fmt.Errorf("CHANNEL_MISSING: channel %d absent from dialogs", channelID)
		}
		if d, id, peerID, ok := dialogMessageOffset(msgs[len(msgs)-1]); ok {
			offsetDate = d
			offsetID = id
			offsetPeer = resolveDialogOffsetPeer(peerID, chats, users)
		} else {
			return nil, fmt.Errorf("%w: channel %d", ErrDialogScanTruncated, channelID)
		}
	}
	return nil, fmt.Errorf("%w: channel %d", ErrDialogScanTruncated, channelID)
}

func resolveDialogOffsetPeer(peer tg.PeerClass, chats []tg.ChatClass, users []tg.UserClass) tg.InputPeerClass {
	switch p := peer.(type) {
	case *tg.PeerChannel:
		for _, c := range chats {
			if ch, ok := c.(*tg.Channel); ok && ch.ID == p.ChannelID {
				return &tg.InputPeerChannel{ChannelID: ch.ID, AccessHash: ch.AccessHash}
			}
		}
	case *tg.PeerChat:
		return &tg.InputPeerChat{ChatID: p.ChatID}
	case *tg.PeerUser:
		for _, u := range users {
			if usr, ok := u.(*tg.User); ok && usr.ID == p.UserID {
				return &tg.InputPeerUser{UserID: usr.ID, AccessHash: usr.AccessHash}
			}
		}
	}
	return &tg.InputPeerEmpty{}
}

func extractCreatedChannel(updates tg.UpdatesClass) *tg.Channel {
	switch u := updates.(type) {
	case *tg.Updates:
		for _, c := range u.Chats {
			if ch, ok := c.(*tg.Channel); ok {
				return ch
			}
		}
	case *tg.UpdatesCombined:
		for _, c := range u.Chats {
			if ch, ok := c.(*tg.Channel); ok {
				return ch
			}
		}
	}
	return nil
}
