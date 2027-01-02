package tg

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"strings"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

const (
	rebuildMaxPages = 500
	rebuildPageSize = 100
)

// RebuildDriveFromTelegram reconstructs a Normal Drive or unlocked Vault VFS directly from
// Telegram captions (ADv1| / ADV1:) and append-only Ops Events (ADOP1| / ADOPV1:).
func (b *GotdBlobStore) RebuildDriveFromTelegram(ctx context.Context, db *sql.DB, drive string, vaultMK []byte) (vfs.RebuildReport, error) {
	if drive == "" {
		drive = "normal"
	}
	if drive == "vault" && len(vaultMK) != 32 {
		return vfs.RebuildReport{}, vfs.ErrVaultLocked
	}
	chID := b.metaInt(ctx, MetaStorageChannelID)
	topicVFSKey := MetaTopicNormalVFSID
	topicKey := MetaTopicNormalID
	if drive == "vault" {
		topicVFSKey = MetaTopicVaultVFSID
		topicKey = MetaTopicVaultID
	}
	topicVFS := b.metaInt(ctx, topicVFSKey)
	targetTopic := b.metaInt(ctx, topicKey)
	if chID == 0 || targetTopic == 0 {
		return vfs.RebuildReport{}, errors.New("tg.rebuild: storage channel not configured")
	}

	var (
		rebuiltMsgs     []vfs.RebuiltMessage
		rebuiltOps      []vfs.RebuiltOp
		scanned         int
		skippedUntagged int
	)

	err := b.runWithUserClient(ctx, func(runCtx context.Context, client *telegram.Client) error {
		peer, pErr := resolveChannelInputPeerWithMeta(runCtx, client.API(), b.metaDB, chID)
		if pErr != nil {
			return pErr
		}

		offsetID := 0
		for page := 0; page < rebuildMaxPages; page++ {
			replies, rErr := client.API().MessagesGetReplies(runCtx, &tg.MessagesGetRepliesRequest{
				Peer:     peer,
				MsgID:    int(targetTopic),
				OffsetID: offsetID,
				Limit:    rebuildPageSize,
			})
			if rErr != nil {
				return fmt.Errorf("scan topic page %d: %w", page, rErr)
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
				if doc == nil {
					continue
				}
				scanned++

				var meta CaptionMeta
				if drive == "vault" {
					dec, found, decErr := DecodeVaultCaption(m.Message, vaultMK)
					if !found || decErr != nil {
						skippedUntagged++
						continue
					}
					meta = dec
				} else {
					dec, found := DecodeNormalCaption(m.Message)
					if !found {
						fallbackName := strings.TrimSpace(extractDocFileName(doc))
						lower := strings.ToLower(fallbackName)
						if fallbackName == "" || strings.Contains(lower, "normal_vfs") || strings.Contains(lower, "vault_vfs") ||
							strings.Contains(lower, "thumb_pack") || lower == "vault_header.json" || lower == ".aerodrive_manifest.json" {
							skippedUntagged++
							continue
						}
						log.Printf("aerodrive: rebuild: keeping untagged Normal Drive doc msg=%d name=%q", m.ID, fallbackName)
						meta = CaptionMeta{
							NodeID:   fmt.Sprintf("tg_%d", m.ID),
							ParentID: vfs.NormalRootID,
							Name:     fallbackName,
							NodeType: "file",
							MimeType: doc.MimeType,
							Size:     doc.Size,
						}
					} else {
						meta = dec
					}
				}

				fileName := strings.TrimSpace(meta.Name)
				if fileName == "" {
					fileName = extractDocFileName(doc)
				}
				mimeType := strings.TrimSpace(meta.MimeType)
				if mimeType == "" {
					mimeType = doc.MimeType
				}
				size := meta.Size
				if size <= 0 {
					size = doc.Size
				}
				blobKind := "individual"
				isEnc := false
				if drive == "vault" {
					isEnc = true
					if meta.NodeType == "zip_folder" {
						blobKind = "vault_volume"
					}
				} else if meta.NodeType == "zip_folder" {
					blobKind = "zip_volume"
				}
				rebuiltMsgs = append(rebuiltMsgs, vfs.RebuiltMessage{
					MsgID:           int64(m.ID),
					ChannelID:       chID,
					TopicID:         targetTopic,
					FileName:        fileName,
					MimeType:        mimeType,
					SizeBytes:       size,
					CipherSizeBytes: doc.Size,
					CreatedAt:       int64(m.Date),
					BlobKind:    blobKind,
					IsEncrypted: isEnc,
					NodeID:      meta.NodeID,
					ParentID:    meta.ParentID,
					ParentPath:  meta.ParentPath,
					NodeType:    meta.NodeType,
					PartIdx:     meta.PartIdx,
					PartTot:     meta.PartTot,
					PartGrp:     meta.PartGrp,
				})
			}
			if len(msgs) < rebuildPageSize || minID == 0 || minID == offsetID {
				break
			}
			offsetID = minID
		}

		// Scan OpsEvents from #Normal-VFS-Backups or #Vault-VFS-Backups across all pages (capped at rebuildMaxPages).
		if topicVFS > 0 {
			opsOffset := 0
			batchSeen := make(map[string]map[int]struct{})
			batchTotal := make(map[string]int)
			for page := 0; page < rebuildMaxPages && runCtx.Err() == nil; page++ {
				replies, rErr := client.API().MessagesGetReplies(runCtx, &tg.MessagesGetRepliesRequest{
					Peer:     peer,
					MsgID:    int(topicVFS),
					OffsetID: opsOffset,
					Limit:    rebuildPageSize,
				})
				if rErr != nil {
					return fmt.Errorf("scan ops page %d: %w", page, rErr)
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
					if m.Media != nil || strings.TrimSpace(m.Message) == "" {
						continue
					}
					ev, found, dErr := DecodeOpsEvent(m.Message, vaultMK)
					if found && dErr == nil && ev.Drive == drive {
						if ev.Op == "mkdir_tree" && len(ev.Tree) > 0 {
							if ev.BatchTot > 1 {
								bKey := fmt.Sprintf("%d:%d", ev.Timestamp, ev.BatchTot)
								if batchSeen[bKey] == nil {
									batchSeen[bKey] = make(map[int]struct{})
								}
								batchSeen[bKey][ev.BatchIdx] = struct{}{}
								batchTotal[bKey] = ev.BatchTot
							}
							for _, fn := range ev.Tree {
								rebuiltOps = append(rebuiltOps, vfs.RebuiltOp{
									Op:          "mkdir",
									NodeID:      fn.ID,
									NewName:     fn.Name,
									NewParentID: fn.ParentID,
									Timestamp:   ev.Timestamp,
									MsgID:       int64(m.ID),
								})
							}
						} else {
							rebuiltOps = append(rebuiltOps, vfs.RebuiltOp{
								Op:          ev.Op,
								NodeID:      ev.NodeID,
								NewName:     ev.NewName,
								NewParentID: ev.NewParentID,
								Timestamp:   ev.Timestamp,
								MsgID:       int64(m.ID),
							})
						}
					}
				}
				if len(msgs) < rebuildPageSize || minID == 0 || minID == opsOffset {
					break
				}
				opsOffset = minID
			}
			for bKey, tot := range batchTotal {
				if len(batchSeen[bKey]) < tot {
					log.Printf("aerodrive: tg.rebuild (%s): incomplete mkdir_tree batch %s (%d/%d chunks)", drive, bKey, len(batchSeen[bKey]), tot)
				}
			}
		}
		return nil
	})
	if err != nil {
		return vfs.RebuildReport{}, fmt.Errorf("tg.rebuild: %w", err)
	}

	b.populateRebuiltZipManifests(ctx, drive, rebuiltMsgs, vaultMK)
	report, err := vfs.ApplyTelegramRebuild(ctx, db, drive, rebuiltMsgs, rebuiltOps)
	if err != nil {
		return vfs.RebuildReport{}, fmt.Errorf("tg.rebuild: apply: %w", err)
	}
	b.relinkThumbPacksAfterRebuild(ctx, db, drive, chID, vaultMK)
	report.ScannedMessages = scanned
	report.SkippedUntagged = skippedUntagged
	return report, nil
}

func extractTGMessageClasses(replies tg.MessagesMessagesClass) []tg.MessageClass {
	switch rr := replies.(type) {
	case *tg.MessagesChannelMessages:
		return rr.Messages
	case *tg.MessagesMessages:
		return rr.Messages
	case *tg.MessagesMessagesSlice:
		return rr.Messages
	default:
		return nil
	}
}

func extractTGDocument(m *tg.Message) *tg.Document {
	if m == nil || m.Media == nil {
		return nil
	}
	md, ok := m.Media.(*tg.MessageMediaDocument)
	if !ok || md.Document == nil {
		return nil
	}
	doc, _ := md.Document.(*tg.Document)
	return doc
}

func extractDocFileName(doc *tg.Document) string {
	if doc == nil {
		return ""
	}
	for _, attr := range doc.Attributes {
		if fa, ok := attr.(*tg.DocumentAttributeFilename); ok {
			return fa.FileName
		}
	}
	return ""
}
