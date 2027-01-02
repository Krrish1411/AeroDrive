package tg

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
	"github.com/krrish1411/aerodrive/backend/internal/secrets"
)

const gotdChunkAlign = int64(512 * 1024)

type uploadMetaKey struct{}

// UploadMeta carries the original filename, MIME type, and optional caption for MTProto uploads.
type UploadMeta struct {
	FileName string
	MimeType string
	Caption  string
}

// WithUploadMeta attaches original filename and MIME metadata onto ctx for CommitVolume.
func WithUploadMeta(ctx context.Context, fileName, mimeType string) context.Context {
	meta, _ := ctx.Value(uploadMetaKey{}).(UploadMeta)
	meta.FileName = fileName
	meta.MimeType = mimeType
	return context.WithValue(ctx, uploadMetaKey{}, meta)
}

// WithUploadCaption attaches a caption onto ctx while preserving any existing UploadMeta fields.
func WithUploadCaption(ctx context.Context, caption string) context.Context {
	meta, _ := ctx.Value(uploadMetaKey{}).(UploadMeta)
	meta.Caption = caption
	return context.WithValue(ctx, uploadMetaKey{}, meta)
}

// GotdBlobStore implements engine.BlobRangeFetcher and engine.VolumeCommitFunc over live gotd/td MTProto.
type GotdBlobStore struct {
	store           *secrets.Store
	storeMu         *sync.Mutex
	pool            *WorkerPool
	metaDB          *sql.DB
	userClient      *UserClient
	pullSemMu       sync.Mutex
	pullSem         chan struct{}
	vaultUnlockedFn func() bool
	commitQueue     *CommitQueue
}

// SetUserClient attaches the shared serialized MTProto UserClient.
func (b *GotdBlobStore) SetUserClient(uc *UserClient) { b.userClient = uc }

// NewGotdBlobStore creates a live MTProto blob store backed by OS-encrypted credentials.
func NewGotdBlobStore(store *secrets.Store, storeMu *sync.Mutex, pool *WorkerPool, metaDB *sql.DB) *GotdBlobStore {
	if storeMu == nil {
		storeMu = &sync.Mutex{}
	}
	return &GotdBlobStore{store: store, storeMu: storeMu, pool: pool, metaDB: metaDB, commitQueue: NewCommitQueue(DefaultCommitInterval)}
}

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

func (b *GotdBlobStore) sessionCreds() (int, string, error) {
	if b.store == nil {
		return 0, "", fmt.Errorf("telegram session not configured")
	}
	b.storeMu.Lock()
	p, err := b.store.Unseal()
	b.storeMu.Unlock()
	if err != nil || p.APIID <= 0 || p.APIHash == "" || len(p.UserSessionBlob) == 0 {
		return 0, "", fmt.Errorf("telegram session not configured")
	}
	return p.APIID, p.APIHash, nil
}

func (b *GotdBlobStore) metaInt(ctx context.Context, key string) int64 {
	if b.metaDB == nil {
		return 0
	}
	var raw string
	if err := b.metaDB.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, key).Scan(&raw); err != nil {
		return 0
	}
	v, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil {
		return 0
	}
	return v
}

func (b *GotdBlobStore) newClient(apiID int, apiHash string) *telegram.Client {
	return telegram.NewClient(apiID, apiHash, telegram.Options{
		SessionStorage: NewEncryptedSessionStorage(b.store, b.storeMu, ""),
		Device:         AeroDriveDeviceConfig(),
	})
}

// CommitVolume streams an archive/vault volume into Telegram storage and returns its permanent IDs.
func (b *GotdBlobStore) CommitVolume(ctx context.Context, kind string, r io.Reader) (string, int64, int64, int64, error) {
	if r == nil {
		return "", 0, 0, 0, fmt.Errorf("tg.gotd.commitVolume: nil reader")
	}
	if _, _, err := b.sessionCreds(); err != nil {
		return "", 0, 0, 0, fmt.Errorf("tg.gotd.commitVolume: %w", err)
	}

	chID := b.metaInt(ctx, MetaStorageChannelID)
	topicKey := MetaTopicNormalID
	switch {
	case kind == "vfs_vault_snapshot":
		topicKey = MetaTopicVaultVFSID
	case strings.Contains(kind, "vfs"):
		topicKey = MetaTopicNormalVFSID
	case kind == "vault_thumb_pack":
		topicKey = MetaTopicVaultThumbsID
	case strings.Contains(kind, "thumb"):
		topicKey = MetaTopicThumbsID
	case strings.Contains(kind, "vault"):
		topicKey = MetaTopicVaultID
	}
	fileName := "aerodrive_volume.zip"
	mimeType := "application/octet-stream"
	msgCaption := "AeroDrive " + kind
	if meta, ok := ctx.Value(uploadMetaKey{}).(UploadMeta); ok {
		if strings.TrimSpace(meta.Caption) != "" {
			msgCaption = ClampTelegramCaption(meta.Caption)
		}
		if kind == "vault_thumb_pack" {
			fileName = "thumb_pack_vault.atp.vault"
		} else if strings.Contains(kind, "vault") && !strings.Contains(kind, "vfs") {
			fileName = "aerodrive_volume.vault"
		} else if kind == "zip_volume" {
			mimeType = "application/zip"
			cleanBase := strings.TrimSpace(filepath.Base(meta.FileName))
			if cleanBase != "" && cleanBase != "." && cleanBase != string(filepath.Separator) {
				if strings.HasSuffix(strings.ToLower(cleanBase), ".zip") {
					fileName = cleanBase
				} else {
					fileName = cleanBase + ".zip"
				}
			} else {
				fileName = "aerodrive_bundle.zip"
			}
		} else if strings.TrimSpace(meta.FileName) != "" {
			fileName = meta.FileName
			if strings.TrimSpace(meta.MimeType) != "" {
				mimeType = meta.MimeType
			}
		}
	} else if kind == "vault_thumb_pack" {
		fileName = "thumb_pack_vault.atp.vault"
	} else if strings.Contains(kind, "vault") && !strings.Contains(kind, "vfs") {
		fileName = "aerodrive_volume.vault"
	}
	topicID := b.metaInt(ctx, topicKey)
	if topicID <= 0 {
		return "", 0, 0, 0, fmt.Errorf("tg.gotd.commitVolume: missing topic id for %q (refusing General topic fallback)", topicKey)
	}

	var msgID int64
	if chID == 0 {
		return "", 0, 0, 0, fmt.Errorf("tg.gotd.commitVolume: storage channel not bound (refusing Saved Messages fallback)")
	}
	runErr := b.runWithUploadReader(ctx, r, func(runCtx context.Context, client *telegram.Client) error {
		ch, pErr := resolveInputChannelWithMeta(runCtx, client.API(), b.metaDB, chID)
		if pErr != nil {
			return fmt.Errorf("resolve storage channel %d failed (refusing Saved Messages fallback): %w", chID, pErr)
		}
		peer := &tg.InputPeerChannel{ChannelID: ch.ChannelID, AccessHash: ch.AccessHash}
		inputFile, uErr := uploadFromReaderSafe(runCtx, client, fileName, r)
		if uErr != nil {
			return uErr
		}
		if b.commitQueue != nil {
			if err := b.commitQueue.Acquire(runCtx); err != nil {
				return err
			}
		}
		req := &tg.MessagesSendMediaRequest{
			Peer:     peer,
			RandomID: randomInt64(),
			Media: &tg.InputMediaUploadedDocument{
				File:     inputFile,
				MimeType: mimeType,
				Attributes: []tg.DocumentAttributeClass{
					&tg.DocumentAttributeFilename{FileName: fileName},
				},
			},
			Message: msgCaption,
		}
		req.SetReplyTo(&tg.InputReplyToMessage{ReplyToMsgID: int(topicID)})
		var updates tg.UpdatesClass
		sErr := withFloodWaitRetry(runCtx, func() error {
			var e error
			updates, e = client.API().MessagesSendMedia(runCtx, req)
			return e
		})
		if sErr != nil {
			return sErr
		}
		msgID = extractSentMsgID(updates)
		return nil
	})
	if runErr != nil {
		runErr = b.handleTopicError(ctx, topicKey, runErr)
		return "", 0, 0, 0, fmt.Errorf("tg.gotd.commitVolume: %w", runErr)
	}
	if curCh := b.metaInt(ctx, MetaStorageChannelID); curCh != 0 && curCh != chID {
		return "", 0, 0, 0, fmt.Errorf("tg.gotd.commitVolume: storage channel switched during upload (%d -> %d)", chID, curCh)
	}
	if msgID <= 0 {
		return "", 0, 0, 0, fmt.Errorf("tg.gotd.commitVolume: missing message id in Telegram response")
	}
	return fmt.Sprintf("%d:%d", chID, msgID), chID, topicID, msgID, nil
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
			RandomID: randomInt64(),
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
