package tg

import (
	"context"

	"github.com/gotd/td/tg"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func attachVFSUpdateDispatcher(d tg.UpdateDispatcher, onVFS func(channelID, msgID int64, fileName string)) {
	d.OnNewChannelMessage(func(_ context.Context, _ tg.Entities, u *tg.UpdateNewChannelMessage) error {
		if onVFS == nil || u == nil {
			return nil
		}
		m, ok := u.Message.(*tg.Message)
		if !ok || m.Media == nil {
			return nil
		}
		peer, ok := m.PeerID.(*tg.PeerChannel)
		if !ok {
			return nil
		}
		md, ok := m.Media.(*tg.MessageMediaDocument)
		if !ok || md.Document == nil {
			return nil
		}
		doc, ok := md.Document.(*tg.Document)
		if !ok {
			return nil
		}
		for _, attr := range doc.Attributes {
			if fa, ok := attr.(*tg.DocumentAttributeFilename); ok {
				if _, _, isSnap := vfs.ClassifySnapshotFilename(fa.FileName); isSnap || fa.FileName == "vault_header.json" {
					onVFS(peer.ChannelID, int64(m.ID), fa.FileName)
				}
				break
			}
		}
		return nil
	})
}
