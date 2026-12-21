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
		{TopicVFSName, MetaTopicVFSID, &topo.VFSTopicID},
		{TopicThumbsName, MetaTopicThumbsID, &topo.ThumbsTopicID},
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
				*req.dest = 0
			} else {
				*req.dest = int(extractSentMsgID(upd))
			}
		}
		_ = m.meta.SetMeta(ctx, req.key, strconv.Itoa(*req.dest))
	}

	if err := m.meta.SetMeta(ctx, MetaStorageChannelID, strconv.FormatInt(inputCh.ChannelID, 10)); err != nil {
		return StorageTopology{}, err
	}
	_ = m.meta.SetMeta(ctx, MetaStorageChannelTitle, title)
	return topo, nil
}

func findChannelByID(ctx context.Context, api *tg.Client, channelID int64) (*tg.Channel, error) {
	dialogs, err := api.MessagesGetDialogs(ctx, &tg.MessagesGetDialogsRequest{
		OffsetPeer: &tg.InputPeerEmpty{},
		Limit:      100,
	})
	if err != nil {
		return nil, err
	}
	var chats []tg.ChatClass
	switch d := dialogs.(type) {
	case *tg.MessagesDialogs:
		chats = d.Chats
	case *tg.MessagesDialogsSlice:
		chats = d.Chats
	}
	for _, c := range chats {
		if ch, ok := c.(*tg.Channel); ok && ch.ID == channelID {
			return ch, nil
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
