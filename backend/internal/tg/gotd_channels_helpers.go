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
	if res, err := api.MessagesGetForumTopics(ctx, &tg.MessagesGetForumTopicsRequest{
		Peer:  peer,
		Limit: 100,
	}); err == nil && res != nil {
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
		var msgs []tg.MessageClass
		var ds []tg.DialogClass
		switch d := dialogs.(type) {
		case *tg.MessagesDialogs:
			chats, msgs, ds = d.Chats, d.Messages, d.Dialogs
		case *tg.MessagesDialogsSlice:
			chats, msgs, ds = d.Chats, d.Messages, d.Dialogs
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
			offsetPeer = &tg.InputPeerEmpty{}
		} else {
			break
		}
	}
	return nil, fmt.Errorf("channel %d not found in your Telegram dialogs", channelID)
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
