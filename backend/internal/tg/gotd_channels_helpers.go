package tg

import (
	"context"
	"fmt"
	"strconv"

	"github.com/gotd/td/tg"
)

func (m *ChannelManager) provisionTopicsOnChannel(
	ctx context.Context,
	api *tg.Client,
	inputCh *tg.InputChannel,
	title string,
) (StorageTopology, error) {
	topo := StorageTopology{ChannelID: inputCh.ChannelID}
	existing := map[string]int{}

	peer := &tg.InputPeerChannel{ChannelID: inputCh.ChannelID, AccessHash: inputCh.AccessHash}
	res, err := api.MessagesGetForumTopics(ctx, &tg.MessagesGetForumTopicsRequest{
		Peer:  peer,
		Limit: 100,
	})
	if err != nil {
		return StorageTopology{}, fmt.Errorf("tg.provisionTopics: list forum topics: %w", err)
	}
	if res != nil {
		for _, tc := range res.Topics {
			if ft, ok := tc.(*tg.ForumTopic); ok {
				existing[ft.Title] = ft.ID
			}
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
			upd, cErr := api.MessagesCreateForumTopic(ctx, &tg.MessagesCreateForumTopicRequest{
				Peer:     peer,
				Title:    req.name,
				RandomID: randomInt64(),
			})
			if cErr != nil {
				return StorageTopology{}, fmt.Errorf("tg.provisionTopics: create topic %q: %w", req.name, cErr)
			}
			*req.dest = int(extractSentMsgID(upd))
		}
		_ = m.meta.SetMeta(ctx, req.key, strconv.Itoa(*req.dest))
	}

	_ = m.meta.SetMeta(ctx, MetaStorageChannelID, strconv.FormatInt(inputCh.ChannelID, 10))
	_ = m.meta.SetMeta(ctx, "storage_channel_access_hash", strconv.FormatInt(inputCh.AccessHash, 10))
	CacheChannelAccessHash(inputCh.ChannelID, inputCh.AccessHash)
	_ = m.meta.SetMeta(ctx, MetaStorageChannelTitle, title)
	return topo, nil
}

func findChannelByID(ctx context.Context, api *tg.Client, channelID int64) (*tg.Channel, error) {
	var offsetDate, offsetID int
	var offsetPeer tg.InputPeerClass = &tg.InputPeerEmpty{}
	for page := 0; page < 5; page++ {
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
			break
		}
		if lastMsg, ok := msgs[len(msgs)-1].(*tg.Message); ok {
			offsetDate = lastMsg.Date
			offsetID = lastMsg.ID
			offsetPeer = resolveDialogOffsetPeer(lastMsg.PeerID, chats, users)
		} else {
			break
		}
	}
	return nil, fmt.Errorf("channel %d not found in your Telegram dialogs", channelID)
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
