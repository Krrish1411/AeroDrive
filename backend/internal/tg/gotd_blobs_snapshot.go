package tg

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
)

func parseBlobRef(blobID string) (chatID, msgID int64, err error) {
	trimmed := strings.TrimSpace(blobID)
	if trimmed == "" {
		return 0, 0, fmt.Errorf("tg.parseBlobRef: empty blob id")
	}
	parts := strings.Split(trimmed, ":")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("tg.parseBlobRef: expected chatID:msgID, got %q", blobID)
	}
	chatID, err = strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return 0, 0, fmt.Errorf("tg.parseBlobRef: invalid chatID in %q: %w", blobID, err)
	}
	msgID, err = strconv.ParseInt(parts[1], 10, 64)
	if err != nil || msgID <= 0 {
		return 0, 0, fmt.Errorf("tg.parseBlobRef: invalid msgID in %q", blobID)
	}
	return chatID, msgID, nil
}

// UploadSnapshot uploads a VFS metadata snapshot to the active channel's topic.
func (b *GotdBlobStore) UploadSnapshot(ctx context.Context, topicKey, fileName, caption string, r io.Reader) error {
	if r == nil {
		return fmt.Errorf("tg.gotd.uploadSnapshot: nil reader")
	}
	chID := b.metaInt(ctx, MetaStorageChannelID)
	if chID == 0 {
		return nil
	}
	topicID := b.metaInt(ctx, topicKey)
	if topicID <= 0 {
		return fmt.Errorf("tg.gotd.uploadSnapshot: missing topic id for %q (refusing General topic fallback)", topicKey)
	}
	randomID := randomInt64()
	err := b.runWithUploadReader(ctx, r, func(runCtx context.Context, client *telegram.Client) error {
		inputFile, uErr := uploadFromReaderSafe(runCtx, client, fileName, r)
		if uErr != nil {
			return uErr
		}
		if b.commitQueue != nil {
			if err := b.commitQueue.Acquire(runCtx); err != nil {
				return err
			}
		}
		peer, pErr := resolveChannelInputPeerWithMeta(runCtx, client.API(), b.metaDB, chID)
		if pErr != nil {
			return pErr
		}
		req := &tg.MessagesSendMediaRequest{
			Peer:     peer,
			RandomID: randomID,
			Media: &tg.InputMediaUploadedDocument{
				File:     inputFile,
				MimeType: "application/octet-stream",
				Attributes: []tg.DocumentAttributeClass{
					&tg.DocumentAttributeFilename{FileName: fileName},
				},
			},
			Message: caption,
		}
		req.SetReplyTo(&tg.InputReplyToMessage{ReplyToMsgID: int(topicID)})
		return withFloodWaitRetry(runCtx, func() error {
			_, sErr := client.API().MessagesSendMedia(runCtx, req)
			return sErr
		})
	})
	if err != nil {
		return b.handleTopicError(ctx, topicKey, err)
	}
	if curCh := b.metaInt(ctx, MetaStorageChannelID); curCh != 0 && curCh != chID {
		return fmt.Errorf("tg.gotd.uploadSnapshot: storage channel switched during upload (%d -> %d)", chID, curCh)
	}
	return nil
}
