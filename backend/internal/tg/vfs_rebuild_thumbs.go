package tg

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/thumbs"
)

const (
	rebuildMaxThumbScan      = 100
	rebuildMaxThumbPackBytes = 4 * 1024 * 1024
)

func advcPlainSizeFromCipher(cipherSize int64) int64 {
	if cipherSize <= int64(crypto.ADVCHeaderSize) {
		return 0
	}
	body := cipherSize - int64(crypto.ADVCHeaderSize)
	full := body / int64(crypto.ADVCCipherBlockSz)
	rem := body % int64(crypto.ADVCCipherBlockSz)
	plain := full * int64(crypto.ADVCPlainBlockSize)
	if rem > int64(crypto.ADVCTagSize) {
		plain += rem - int64(crypto.ADVCTagSize)
	}
	return plain
}

type rebuildThumbCandidate struct {
	msgID int
	size  int64
}

func (b *GotdBlobStore) relinkThumbPacksAfterRebuild(ctx context.Context, db *sql.DB, drive string, chID int64, vaultMK []byte) {
	topicKey := MetaTopicThumbsID
	kind := "thumb_pack"
	isEnc := 0
	if drive == "vault" {
		if len(vaultMK) != 32 {
			return
		}
		topicKey = MetaTopicVaultThumbsID
		kind = "vault_thumb_pack"
		isEnc = 1
	}
	topicID := b.metaInt(ctx, topicKey)
	if chID <= 0 || topicID <= 0 {
		return
	}

	rows, err := db.QueryContext(ctx, `SELECT id FROM nodes WHERE node_type != 'folder'`)
	if err != nil {
		return
	}
	validNodes := make(map[string]bool)
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil && id != "" {
			validNodes[id] = true
		}
	}
	_ = rows.Close()
	if len(validNodes) == 0 {
		return
	}

	var candidates []rebuildThumbCandidate
	scanErr := b.runWithClient(ctx, func(runCtx context.Context, client *telegram.Client) error {
		peer, pErr := resolveChannelInputPeerWithMeta(runCtx, client.API(), b.metaDB, chID)
		if pErr != nil {
			return pErr
		}
		offsetID := 0
		for page := 0; page < rebuildMaxPages && runCtx.Err() == nil; page++ {
			var replies tg.MessagesMessagesClass
			rErr := withFloodWaitRetry(runCtx, func() error {
				var e error
				replies, e = client.API().MessagesGetReplies(runCtx, &tg.MessagesGetRepliesRequest{
					Peer:     peer,
					MsgID:    int(topicID),
					OffsetID: offsetID,
					Limit:    rebuildMaxThumbScan,
				})
				return e
			})
			if rErr != nil {
				return rErr
			}
			msgs := extractTGMessageClasses(replies)
			if len(msgs) == 0 {
				break
			}
			minID := 0
			for _, mc := range msgs {
				m, ok := mc.(*tg.Message)
				if !ok {
					continue
				}
				if minID == 0 || m.ID < minID {
					minID = m.ID
				}
				doc := extractTGDocument(m)
				if doc == nil || doc.Size <= 0 || doc.Size > rebuildMaxThumbPackBytes {
					continue
				}
				lower := strings.ToLower(extractDocFileName(doc))
				if strings.Contains(lower, "thumb_pack") || strings.HasSuffix(lower, ".atp") || strings.HasSuffix(lower, ".atp.vault") {
					candidates = append(candidates, rebuildThumbCandidate{msgID: m.ID, size: doc.Size})
				}
			}
			if len(msgs) < rebuildMaxThumbScan || minID == 0 || minID == offsetID {
				break
			}
			offsetID = minID
		}
		return nil
	})
	if scanErr != nil || len(candidates) == 0 {
		return
	}

	linkedNodes := make(map[string]bool)
	now := time.Now().Unix()
	for _, c := range candidates {
		if ctx.Err() != nil {
			return
		}
		blobID := fmt.Sprintf("%d:%d", chID, c.msgID)
		var raw []byte
		var fErr error
		if drive == "vault" {
			plainLen := advcPlainSizeFromCipher(c.size)
			if plainLen <= 0 {
				continue
			}
			raw, fErr = crypto.DecryptRange(ctx, func(cCtx context.Context, cOff, cLen int64) ([]byte, error) {
				return b.FetchBlobRange(cCtx, blobID, cOff, cLen)
			}, vaultMK, 0, plainLen)
		} else {
			raw, fErr = b.FetchBlobRange(ctx, blobID, 0, c.size)
		}
		if fErr != nil || len(raw) == 0 {
			clear(raw)
			continue
		}
		_, entries, hasFooter := thumbs.StripPackFooter(raw)
		clear(raw)
		if !hasFooter || len(entries) == 0 {
			continue
		}
		var matched []thumbs.ActivePackEntry
		for _, e := range entries {
			if validNodes[e.NodeID] && !linkedNodes[e.NodeID] {
				matched = append(matched, e)
			}
		}
		if len(matched) == 0 {
			continue
		}
		tx, txErr := db.BeginTx(ctx, nil)
		if txErr != nil {
			log.Printf("aerodrive: rebuild: begin tx for thumb pack %s failed: %v", blobID, txErr)
			continue
		}
		_, insErr := tx.ExecContext(ctx, `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, blake3_hash, ref_count, dead_bytes, is_encrypted, created_at)
VALUES (?, ?, ?, ?, ?, ?, NULL, ?, 0, ?, ?)
ON CONFLICT(id) DO UPDATE SET
  kind = excluded.kind,
  channel_id = excluded.channel_id,
  topic_id = excluded.topic_id,
  message_id = excluded.message_id,
  size_bytes = excluded.size_bytes,
  ref_count = excluded.ref_count,
  is_encrypted = excluded.is_encrypted`,
			blobID, kind, chID, topicID, int64(c.msgID), c.size, int64(len(matched)), isEnc, now)
		if insErr != nil {
			log.Printf("aerodrive: rebuild: upsert thumb pack blob %s failed: %v", blobID, insErr)
			_ = tx.Rollback()
			continue
		}
		for _, e := range matched {
			if _, uErr := tx.ExecContext(ctx, `UPDATE nodes SET thumb_blob_id = ?, thumb_offset = ?, thumb_size = ? WHERE id = ?`, blobID, e.Offset, e.Size, e.NodeID); uErr != nil {
				log.Printf("aerodrive: rebuild: link thumb node %s to pack %s failed: %v", e.NodeID, blobID, uErr)
				_ = tx.Rollback()
				matched = nil
				break
			}
		}
		if len(matched) == 0 {
			_ = tx.Rollback()
			continue
		}
		if cErr := tx.Commit(); cErr != nil {
			log.Printf("aerodrive: rebuild: commit thumb pack %s failed: %v", blobID, cErr)
			_ = tx.Rollback()
			continue
		}
		for _, e := range matched {
			linkedNodes[e.NodeID] = true
		}
		log.Printf("aerodrive: rebuild: relinked %d %s thumbnails from pack %s", len(matched), drive, blobID)
	}
}
