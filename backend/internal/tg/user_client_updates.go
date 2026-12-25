package tg

import (
	"context"

	"github.com/gotd/td/tg"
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
				if fa.FileName == "normal_vfs.db.zst" || fa.FileName == "vault_vfs.vdb" || fa.FileName == "vault_header.json" {
					onVFS(peer.ChannelID, int64(m.ID), fa.FileName)
				}
				break
			}
		}
		return nil
	})
}
