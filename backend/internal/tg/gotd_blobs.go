package tg

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/uploader"
	"github.com/gotd/td/tg"
	"github.com/krrish1411/aerodrive/backend/internal/secrets"
)

const gotdChunkAlign = int64(512 * 1024)

type uploadMetaKey struct{}

// UploadMeta carries the original filename and MIME type for individual MTProto uploads.
type UploadMeta struct {
	FileName string
	MimeType string
}

// WithUploadMeta attaches original filename and MIME metadata onto ctx for CommitVolume.
func WithUploadMeta(ctx context.Context, fileName, mimeType string) context.Context {
	return context.WithValue(ctx, uploadMetaKey{}, UploadMeta{FileName: fileName, MimeType: mimeType})
}

// GotdBlobStore implements engine.BlobRangeFetcher and engine.VolumeCommitFunc over live gotd/td MTProto.
type GotdBlobStore struct {
	store      *secrets.Store
	storeMu    *sync.Mutex
	pool       *WorkerPool
	metaDB     *sql.DB
	userClient *UserClient
}

// SetUserClient attaches the shared serialized MTProto UserClient.
func (b *GotdBlobStore) SetUserClient(uc *UserClient) { b.userClient = uc }

// NewGotdBlobStore creates a live MTProto blob store backed by OS-encrypted credentials.
func NewGotdBlobStore(store *secrets.Store, storeMu *sync.Mutex, pool *WorkerPool, metaDB *sql.DB) *GotdBlobStore {
	if storeMu == nil {
		storeMu = &sync.Mutex{}
	}
	return &GotdBlobStore{store: store, storeMu: storeMu, pool: pool, metaDB: metaDB}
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

// FetchBlobRange reads exact logical slice [offset, offset+length) strictly in RAM using upload.getFile.
func (b *GotdBlobStore) FetchBlobRange(ctx context.Context, blobID string, offset, length int64) ([]byte, error) {
	if offset < 0 || length <= 0 {
		return nil, fmt.Errorf("tg.gotd.fetchBlobRange: invalid range offset=%d length=%d", offset, length)
	}
	chatID, msgID, err := parseBlobRef(blobID)
	if err != nil {
		return nil, fmt.Errorf("tg.gotd.fetchBlobRange: %w", err)
	}
	apiID, apiHash, err := b.sessionCreds()
	if err != nil {
		return nil, fmt.Errorf("tg.gotd.fetchBlobRange: %w", err)
	}

	out := make([]byte, 0, length)
	runFetch := func(runCtx context.Context, client *telegram.Client) error {
		doc, dErr := resolveMessageDocumentWithMeta(runCtx, client.API(), b.metaDB, chatID, int(msgID))
		if dErr != nil {
			return dErr
		}
		loc := &tg.InputDocumentFileLocation{
			ID:            doc.ID,
			AccessHash:    doc.AccessHash,
			FileReference: doc.FileReference,
		}
		end := offset + length
		aligned := (offset / gotdChunkAlign) * gotdChunkAlign
		for cur := aligned; cur < end; cur += gotdChunkAlign {
			res, fErr := uploadGetFileWithMigrate(runCtx, client, loc, cur, int(gotdChunkAlign))
			if fErr != nil {
				return fErr
			}
			uf, ok := res.(*tg.UploadFile)
			if !ok || len(uf.Bytes) == 0 {
				break
			}
			sStart := max(int64(0), offset-cur)
			sEnd := min(int64(len(uf.Bytes)), end-cur)
			if sStart < sEnd {
				out = append(out, uf.Bytes[sStart:sEnd]...)
			}
			if int64(len(uf.Bytes)) < gotdChunkAlign {
				break
			}
		}
		return nil
	}
	var runErr error
	if b.userClient != nil {
		runErr = b.userClient.Run(ctx, runFetch)
	} else {
		client := b.newClient(apiID, apiHash)
		runErr = client.Run(ctx, func(runCtx context.Context) error { return runFetch(runCtx, client) })
	}
	if runErr != nil {
		return nil, fmt.Errorf("tg.gotd.fetchBlobRange: %w", runErr)
	}
	return out, nil
}

// CommitVolume streams an archive/vault volume into Telegram storage and returns its permanent IDs.
func (b *GotdBlobStore) CommitVolume(ctx context.Context, kind string, r io.Reader) (string, int64, int64, int64, error) {
	if r == nil {
		return "", 0, 0, 0, fmt.Errorf("tg.gotd.commitVolume: nil reader")
	}
	apiID, apiHash, err := b.sessionCreds()
	if err != nil {
		return "", 0, 0, 0, fmt.Errorf("tg.gotd.commitVolume: %w", err)
	}

	chID := b.metaInt(ctx, MetaStorageChannelID)
	topicKey := MetaTopicNormalID
	switch {
	case strings.Contains(kind, "vfs"):
		topicKey = MetaTopicVFSID
	case strings.Contains(kind, "thumb"):
		topicKey = MetaTopicThumbsID
	case strings.Contains(kind, "vault"):
		topicKey = MetaTopicVaultID
	}
	fileName := "aerodrive_volume.zip"
	mimeType := "application/octet-stream"
	if meta, ok := ctx.Value(uploadMetaKey{}).(UploadMeta); ok {
		if strings.Contains(kind, "vault") && !strings.Contains(kind, "vfs") {
			fileName = "aerodrive_volume.vault"
		} else if kind == "zip_volume" {
			mimeType = "application/zip"
			if strings.HasSuffix(strings.ToLower(meta.FileName), ".zip") {
				fileName = meta.FileName
			} else {
				fileName = "aerodrive_bundle.zip"
			}
		} else if strings.TrimSpace(meta.FileName) != "" {
			fileName = meta.FileName
			if strings.TrimSpace(meta.MimeType) != "" {
				mimeType = meta.MimeType
			}
		}
	} else if strings.Contains(kind, "vault") && !strings.Contains(kind, "vfs") {
		fileName = "aerodrive_volume.vault"
	}
	topicID := b.metaInt(ctx, topicKey)

	var msgID int64
	if chID == 0 {
		return "", 0, 0, 0, fmt.Errorf("tg.gotd.commitVolume: storage channel not bound (refusing Saved Messages fallback)")
	}
	client := b.newClient(apiID, apiHash)
	runErr := client.Run(ctx, func(runCtx context.Context) error {
		ch, pErr := resolveInputChannelWithMeta(runCtx, client.API(), b.metaDB, chID)
		if pErr != nil {
			return fmt.Errorf("resolve storage channel %d failed (refusing Saved Messages fallback): %w", chID, pErr)
		}
		peer := &tg.InputPeerChannel{ChannelID: ch.ChannelID, AccessHash: ch.AccessHash}
		inputFile, uErr := uploader.NewUploader(client.API()).FromReader(runCtx, fileName, r)
		if uErr != nil {
			return uErr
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
			Message: "AeroDrive " + kind,
		}
		if topicID > 0 {
			req.SetReplyTo(&tg.InputReplyToMessage{ReplyToMsgID: int(topicID)})
		}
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
		return "", 0, 0, 0, fmt.Errorf("tg.gotd.commitVolume: %w", runErr)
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
	apiID, apiHash, err := b.sessionCreds()
	if err != nil {
		return fmt.Errorf("tg.gotd.uploadSnapshot: %w", err)
	}
	chID := b.metaInt(ctx, MetaStorageChannelID)
	topicID := b.metaInt(ctx, topicKey)
	if chID == 0 {
		return nil
	}
	client := b.newClient(apiID, apiHash)
	return client.Run(ctx, func(runCtx context.Context) error {
		inputFile, uErr := uploader.NewUploader(client.API()).FromReader(runCtx, fileName, r)
		if uErr != nil {
			return uErr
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
		if topicID > 0 {
			req.SetReplyTo(&tg.InputReplyToMessage{ReplyToMsgID: int(topicID)})
		}
		_, sErr := client.API().MessagesSendMedia(runCtx, req)
		return sErr
	})
}
