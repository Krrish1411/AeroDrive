package tg

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
)

func TestAttachVFSUpdateDispatcherFiltersVFSFiles(t *testing.T) {
	dispatcher := tg.NewUpdateDispatcher()
	var mu sync.Mutex
	var gotChannel, gotMsg int64
	var gotFile string

	attachVFSUpdateDispatcher(dispatcher, func(channelID, msgID int64, fileName string) {
		mu.Lock()
		gotChannel = channelID
		gotMsg = msgID
		gotFile = fileName
		mu.Unlock()
	})

	makeUpdate := func(chID int64, msgID int, name string) *tg.Updates {
		return &tg.Updates{
			Updates: []tg.UpdateClass{
				&tg.UpdateNewChannelMessage{
					Message: &tg.Message{
						ID:     msgID,
						PeerID: &tg.PeerChannel{ChannelID: chID},
						Media: &tg.MessageMediaDocument{
							Document: &tg.Document{
								Attributes: []tg.DocumentAttributeClass{
									&tg.DocumentAttributeFilename{FileName: name},
								},
							},
						},
					},
				},
			},
		}
	}

	if err := dispatcher.Handle(context.Background(), makeUpdate(12345, 77, "photo.jpg")); err != nil {
		t.Fatalf("handle non-vfs failed: %v", err)
	}
	if gotFile != "" {
		t.Fatalf("expected non-vfs file to be ignored, got %q", gotFile)
	}

	if err := dispatcher.Handle(context.Background(), makeUpdate(12345, 88, "vfs_daily_2026-12-31_Thu.db.zst")); err != nil {
		t.Fatalf("handle vfs failed: %v", err)
	}
	if gotChannel != 12345 || gotMsg != 88 || gotFile != "vfs_daily_2026-12-31_Thu.db.zst" {
		t.Fatalf("unexpected VFS callback args: ch=%d msg=%d file=%q", gotChannel, gotMsg, gotFile)
	}
}

func TestUserClientUnconfiguredReturnsSessionExpired(t *testing.T) {
	uc := NewUserClient(nil, nil, nil)
	defer uc.Close()
	err := uc.Run(context.Background(), func(_ context.Context, _ *telegram.Client) error {
		return nil
	})
	if !errors.Is(err, ErrSessionExpired) {
		t.Fatalf("expected ErrSessionExpired, got %v", err)
	}
}
