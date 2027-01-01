package tg

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/binary"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gotd/td/tg"
)

type cachedDoc struct {
	doc       *tg.Document
	expiresAt time.Time
}

var (
	channelHashCache sync.Map // map["<workerID>:<channelID>"]int64
	docCache         = newBoundedDocCache(maxDocCacheEntries)
)

// PurgeRefCaches clears all session-scoped channel access_hash and document caches in RAM.
func PurgeRefCaches() {
	channelHashCache.Range(func(k, _ any) bool {
		channelHashCache.Delete(k)
		return true
	})
	docCache.Clear()
}

// CacheChannelAccessHash stores a user-session channel's access_hash in RAM for 0-RPC peer resolution.
func CacheChannelAccessHash(channelID, accessHash int64) {
	CacheChannelAccessHashForWorker("user", channelID, accessHash)
}

// CacheChannelAccessHashForWorker stores a session-scoped channel access_hash in RAM.
func CacheChannelAccessHashForWorker(workerID string, channelID, accessHash int64) {
	if channelID > 0 && accessHash != 0 {
		channelHashCache.Store(channelHashCacheKey(workerID, channelID), accessHash)
	}
}

func invalidateCachedDocument(ctx context.Context, chatID int64, msgID int) {
	docCache.Delete(docCacheKey(workerScopeFromCtx(ctx), chatID, msgID))
}

func resolveMessageDocumentWithMeta(ctx context.Context, api *tg.Client, metaDB *sql.DB, chatID int64, msgID int) (*tg.Document, error) {
	cacheKey := docCacheKey(workerScopeFromCtx(ctx), chatID, msgID)
	if doc, ok := docCache.Get(cacheKey); ok {
		return doc, nil
	}
	idInput := []tg.InputMessageClass{&tg.InputMessageID{ID: msgID}}
	var res tg.MessagesMessagesClass
	var err error
	if chatID == 0 {
		res, err = api.MessagesGetMessages(ctx, idInput)
	} else {
		ch, cErr := resolveInputChannelWithMeta(ctx, api, metaDB, chatID)
		if cErr != nil {
			return nil, cErr
		}
		res, err = api.ChannelsGetMessages(ctx, &tg.ChannelsGetMessagesRequest{Channel: ch, ID: idInput})
	}
	if err != nil {
		return nil, err
	}
	var msgs []tg.MessageClass
	switch v := res.(type) {
	case *tg.MessagesMessages:
		msgs = v.Messages
	case *tg.MessagesMessagesSlice:
		msgs = v.Messages
	case *tg.MessagesChannelMessages:
		msgs = v.Messages
	}
	for _, mc := range msgs {
		m, ok := mc.(*tg.Message)
		if !ok || m.ID != msgID {
			continue
		}
		if md, ok := m.Media.(*tg.MessageMediaDocument); ok {
			if doc, ok := md.Document.(*tg.Document); ok {
				docCache.Set(cacheKey, doc, 5*time.Minute)
				return doc, nil
			}
		}
	}
	return nil, fmt.Errorf("document not found for %d:%d", chatID, msgID)
}

func resolveMessageDocument(ctx context.Context, api *tg.Client, chatID int64, msgID int) (*tg.Document, error) {
	return resolveMessageDocumentWithMeta(ctx, api, nil, chatID, msgID)
}

func resolveInputChannelWithMeta(ctx context.Context, api *tg.Client, metaDB *sql.DB, channelID int64) (*tg.InputChannel, error) {
	scope := workerScopeFromCtx(ctx)
	hashKey := channelHashCacheKey(scope, channelID)
	if v, ok := channelHashCache.Load(hashKey); ok {
		if h, ok2 := v.(int64); ok2 && h != 0 {
			return &tg.InputChannel{ChannelID: channelID, AccessHash: h}, nil
		}
	}
	if scope == "user" && metaDB != nil {
		var idRaw, hashRaw string
		_ = metaDB.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, MetaStorageChannelID).Scan(&idRaw)
		_ = metaDB.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'storage_channel_access_hash'`).Scan(&hashRaw)
		storedID, _ := strconv.ParseInt(strings.TrimSpace(idRaw), 10, 64)
		storedHash, _ := strconv.ParseInt(strings.TrimSpace(hashRaw), 10, 64)
		if storedID == channelID && storedHash != 0 {
			CacheChannelAccessHashForWorker(scope, channelID, storedHash)
			return &tg.InputChannel{ChannelID: channelID, AccessHash: storedHash}, nil
		}
	}
	var knownHash int64
	if scope == "user" && metaDB != nil {
		var idRaw, hashRaw string
		_ = metaDB.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, MetaStorageChannelID).Scan(&idRaw)
		_ = metaDB.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'storage_channel_access_hash'`).Scan(&hashRaw)
		if sid, _ := strconv.ParseInt(strings.TrimSpace(idRaw), 10, 64); sid == channelID {
			knownHash, _ = strconv.ParseInt(strings.TrimSpace(hashRaw), 10, 64)
		}
	}
	var ch *tg.Channel
	var err error
	if knownHash != 0 {
		ch, err = resolveChannelDirect(ctx, api, channelID, knownHash)
	}
	if ch == nil {
		ch, err = findChannelByID(ctx, api, channelID)
	}
	if err != nil {
		return nil, err
	}
	CacheChannelAccessHashForWorker(scope, ch.ID, ch.AccessHash)
	if scope == "user" && metaDB != nil {
		_, _ = metaDB.ExecContext(ctx, `INSERT OR REPLACE INTO meta (key, value) VALUES ('storage_channel_access_hash', ?)`, strconv.FormatInt(ch.AccessHash, 10))
	}
	return &tg.InputChannel{ChannelID: ch.ID, AccessHash: ch.AccessHash}, nil
}

func resolveInputChannel(ctx context.Context, api *tg.Client, channelID int64) (*tg.InputChannel, error) {
	return resolveInputChannelWithMeta(ctx, api, nil, channelID)
}

func resolveChannelInputPeerWithMeta(ctx context.Context, api *tg.Client, metaDB *sql.DB, channelID int64) (*tg.InputPeerChannel, error) {
	ch, err := resolveInputChannelWithMeta(ctx, api, metaDB, channelID)
	if err != nil {
		return nil, err
	}
	return &tg.InputPeerChannel{ChannelID: ch.ChannelID, AccessHash: ch.AccessHash}, nil
}

func resolveChannelInputPeer(ctx context.Context, api *tg.Client, channelID int64) (*tg.InputPeerChannel, error) {
	return resolveChannelInputPeerWithMeta(ctx, api, nil, channelID)
}

func extractSentMsgID(updates tg.UpdatesClass) int64 {
	switch u := updates.(type) {
	case *tg.UpdateShortSentMessage:
		return int64(u.ID)
	case *tg.Updates:
		for _, item := range u.Updates {
			if id, ok := item.(*tg.UpdateMessageID); ok && id.ID > 0 {
				return int64(id.ID)
			}
			if nm, ok := item.(*tg.UpdateNewMessage); ok {
				if m, ok := nm.Message.(*tg.Message); ok && m.ID > 0 {
					return int64(m.ID)
				}
			}
			if ncm, ok := item.(*tg.UpdateNewChannelMessage); ok {
				if m, ok := ncm.Message.(*tg.Message); ok && m.ID > 0 {
					return int64(m.ID)
				}
			}
		}
	}
	return 0
}

func randomInt64() int64 {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return int64(binary.LittleEndian.Uint64(b[:]))
}
