package tg

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/downloader"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"github.com/krrish1411/aerodrive/backend/internal/config"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

// VFSPullResult reports the outcome of pulling the latest remote VFS snapshots from
// #Normal-VFS-Backups and #Vault-VFS-Backups.
type VFSPullResult struct {
	RestoredNodes       int    `json:"restored_nodes"`
	VaultRestored       bool   `json:"vault_restored"`
	VaultHeaderRestored bool   `json:"vault_header_restored,omitempty"`
	NormalMsgID         int64  `json:"normal_msg_id"`
	VaultMsgID          int64  `json:"vault_msg_id"`
	ChannelMissing      bool   `json:"channel_missing,omitempty"`
	RemoteEmptyMismatch bool   `json:"remote_empty_mismatch,omitempty"`
	SkippedReason       string `json:"skipped_reason,omitempty"`
}

func isChannelDeletedErr(err error) bool {
	if err == nil { return false }
	if tgerr.Is(err, "CHANNEL_INVALID") || tgerr.Is(err, "CHANNEL_PRIVATE") || tgerr.Is(err, "CHANNEL_PUBLIC_GROUP_NA") || tgerr.Is(err, "PEER_ID_INVALID") { return true }
	msg := err.Error()
	return strings.Contains(msg, "not found in dialogs") || strings.Contains(msg, "CHANNEL_INVALID") || strings.Contains(msg, "CHANNEL_PRIVATE")
}

type snapCandidate struct {
	msgID int64
	doc   *tg.Document
}

const maxVFSSnapshotBytes = 64 * 1024 * 1024

var pullMu sync.Mutex

// PullLatestVFSSnapshots downloads the newest non-empty normal snapshot from #Normal-VFS-Backups
// and vault snapshot + vault_header.json from #Vault-VFS-Backups while preserving local channel metadata.
func (b *GotdBlobStore) PullLatestVFSSnapshots(
	ctx context.Context,
	normalDB *sql.DB,
	vaultDBPath string,
	vaultUnlocked bool,
) (VFSPullResult, error) {
	pullMu.Lock()
	defer pullMu.Unlock()
	if normalDB == nil {
		return VFSPullResult{SkippedReason: "no_db"}, nil
	}
	chID := b.metaInt(ctx, MetaStorageChannelID)
	normalTopicVFSID := b.metaInt(ctx, MetaTopicNormalVFSID)
	vaultTopicVFSID := b.metaInt(ctx, MetaTopicVaultVFSID)
	if chID <= 0 || (normalTopicVFSID <= 0 && vaultTopicVFSID <= 0) {
		return VFSPullResult{SkippedReason: "no_channel"}, nil
	}
	var normalCands, vaultCands, headerCands []snapCandidate
	var res VFSPullResult
	runErr := b.runWithClient(ctx, func(runCtx context.Context, client *telegram.Client) error {
		ch, pErr := resolveInputChannelWithMeta(runCtx, client.API(), normalDB, chID)
		if pErr != nil {
			if isChannelDeletedErr(pErr) {
				res.ChannelMissing = true
				res.SkippedReason = "channel_missing"
				return nil
			}
			return pErr
		}
		peer := &tg.InputPeerChannel{ChannelID: ch.ChannelID, AccessHash: ch.AccessHash}
		fetchTopicMsgs := func(topicID int64) ([]tg.MessageClass, error) {
			if topicID <= 0 {
				return nil, nil
			}
			replies, rErr := client.API().MessagesGetReplies(runCtx, &tg.MessagesGetRepliesRequest{
				Peer:  peer,
				MsgID: int(topicID),
				Limit: 40,
			})
			if rErr != nil {
				return nil, rErr
			}
			return extractTGMessageClasses(replies), nil
		}
		normalMsgs, nErr := fetchTopicMsgs(normalTopicVFSID)
		if nErr != nil && isChannelDeletedErr(nErr) {
			res.ChannelMissing = true
			res.SkippedReason = "channel_missing"
			return nil
		}
		if nErr != nil {
			return nErr
		}
		for _, mc := range normalMsgs {
			m, ok := mc.(*tg.Message)
			if !ok {
				continue
			}
			doc := extractTGDocument(m)
			if doc == nil {
				continue
			}
			if drv, _, ok := vfs.ClassifySnapshotFilename(extractDocFileName(doc)); ok && drv == "normal" {
				normalCands = append(normalCands, snapCandidate{msgID: int64(m.ID), doc: doc})
			}
		}
		if vaultTopicVFSID > 0 {
			offsetID := 0
			for page := 0; page < 5; page++ {
				replies, vErr := client.API().MessagesGetReplies(runCtx, &tg.MessagesGetRepliesRequest{
					Peer:     peer,
					MsgID:    int(vaultTopicVFSID),
					OffsetID: offsetID,
					Limit:    100,
				})
				if vErr != nil {
					log.Printf("tg.pullVFSSnapshots: fetch vault topic page %d failed: %v", page, vErr)
					break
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
					fname := strings.TrimSpace(extractDocFileName(doc))
					if strings.EqualFold(fname, "vault_header.json") {
						headerCands = append(headerCands, snapCandidate{msgID: int64(m.ID), doc: doc})
					} else if drv, _, ok := vfs.ClassifySnapshotFilename(fname); ok && drv == "vault" {
						vaultCands = append(vaultCands, snapCandidate{msgID: int64(m.ID), doc: doc})
					}
				}
				if (len(headerCands) > 0 && len(vaultCands) > 0) || len(msgs) < 100 || minID <= 0 {
					break
				}
				offsetID = minID
			}
		}

		sort.Slice(normalCands, func(i, j int) bool { return normalCands[i].msgID > normalCands[j].msgID })
		sort.Slice(vaultCands, func(i, j int) bool { return vaultCands[i].msgID > vaultCands[j].msgID })
		sort.Slice(headerCands, func(i, j int) bool { return headerCands[i].msgID > headerCands[j].msgID })

		dl := downloader.NewDownloader()
		localCount := countUserNodes(runCtx, normalDB)
		lastPulledNormal := b.metaInt(runCtx, "last_pulled_normal_msg_id")

		if len(normalCands) == 0 && localCount > 0 && b.metaInt(runCtx, "has_ever_synced_non_empty") == 1 {
			res.RemoteEmptyMismatch = true
		}

		force := isForcePull(ctx)
		for idx, cand := range normalCands {
			if !force && localCount > 0 && cand.msgID <= lastPulledNormal {
				break
			}
			if cand.doc.Size > maxVFSSnapshotBytes {
				continue
			}
			var buf bytes.Buffer
			loc := &tg.InputDocumentFileLocation{
				ID:            cand.doc.ID,
				AccessHash:    cand.doc.AccessHash,
				FileReference: cand.doc.FileReference,
			}
			if _, dErr := dl.Download(client.API(), loc).Stream(runCtx, &buf); dErr != nil {
				continue
			}
			rawDB, zErr := vfs.DecompressSnapshot(buf.Bytes())
			if zErr != nil {
				continue
			}
			nCount, tmpPath, tErr := writeTempSQLiteAndCount(runCtx, rawDB)
			if tErr != nil {
				continue
			}
			if nCount == 0 && idx < len(normalCands)-1 {
				_ = os.Remove(tmpPath)
				continue
			}
			restored, rsErr := restoreNormalSnapshot(runCtx, normalDB, tmpPath)
			_ = os.Remove(tmpPath)
			if rsErr != nil {
				return rsErr
			}
			res.RestoredNodes = restored
			res.NormalMsgID = cand.msgID
			if err := vfs.RecordLastSyncedNodeCount(runCtx, normalDB, restored); err != nil {
				return err
			}
			if _, err := normalDB.ExecContext(runCtx, `INSERT OR REPLACE INTO meta (key, value) VALUES ('last_pulled_normal_msg_id', ?)`, strconv.FormatInt(cand.msgID, 10)); err != nil {
				return err
			}
			if restored > 0 {
				if _, err := normalDB.ExecContext(runCtx, `INSERT OR REPLACE INTO meta (key, value) VALUES ('has_ever_synced_non_empty', '1')`); err != nil {
					return err
				}
			}
			break
		}

		dirtyVault := b.metaInt(runCtx, "dirty_vault") == 1
		if vaultDBPath != "" && len(headerCands) > 0 {
			vhPath := filepath.Join(filepath.Dir(vaultDBPath), "vault_header.json")
			_, vhStatErr := os.Stat(vhPath)
			vhMissing := os.IsNotExist(vhStatErr)
			lastPulledHeader := b.metaInt(runCtx, "last_pulled_vault_header_msg_id")
			hc := headerCands[0]
			if (vhMissing || (!vaultUnlocked && !dirtyVault && hc.msgID > lastPulledHeader)) && hc.doc.Size <= 256*1024 {
				var hbuf bytes.Buffer
				hloc := &tg.InputDocumentFileLocation{ID: hc.doc.ID, AccessHash: hc.doc.AccessHash, FileReference: hc.doc.FileReference}
				if _, dErr := dl.Download(client.API(), hloc).Stream(runCtx, &hbuf); dErr != nil {
					log.Printf("tg.pullVFSSnapshots: download vault_header.json (msg %d) failed: %v", hc.msgID, dErr)
				} else if hbuf.Len() > 0 {
					if wErr := config.AtomicWriteFile(vhPath, hbuf.Bytes(), 0o600); wErr != nil {
						log.Printf("tg.pullVFSSnapshots: write vault_header.json failed: %v", wErr)
					} else {
						res.VaultHeaderRestored = true
						if _, mErr := normalDB.ExecContext(runCtx, `INSERT OR REPLACE INTO meta (key, value) VALUES ('last_pulled_vault_header_msg_id', ?)`, strconv.FormatInt(hc.msgID, 10)); mErr != nil {
							log.Printf("tg.pullVFSSnapshots: meta last_pulled_vault_header_msg_id failed: %v", mErr)
						}
					}
				}
			}
		}

		lastPulledVault := b.metaInt(runCtx, "last_pulled_vault_msg_id")
		_, statErr := os.Stat(vaultDBPath)
		vaultMissing := os.IsNotExist(statErr)
		if !vaultUnlocked && !dirtyVault && len(vaultCands) > 0 && vaultDBPath != "" {
			vc := vaultCands[0]
			if (vaultMissing || vc.msgID > lastPulledVault) && vc.doc.Size <= maxVFSSnapshotBytes {
				var vbuf bytes.Buffer
				loc := &tg.InputDocumentFileLocation{ID: vc.doc.ID, AccessHash: vc.doc.AccessHash, FileReference: vc.doc.FileReference}
				if _, dErr := dl.Download(client.API(), loc).Stream(runCtx, &vbuf); dErr != nil {
					log.Printf("tg.pullVFSSnapshots: download vault.vdb (msg %d) failed: %v", vc.msgID, dErr)
				} else if vbuf.Len() > 0 {
					if !vaultMissing {
						if prev, rErr := os.ReadFile(vaultDBPath); rErr == nil && len(prev) > 0 {
							if bErr := config.AtomicWriteFile(vaultDBPath+".bak", prev, 0o600); bErr != nil {
								log.Printf("tg.pullVFSSnapshots: backup vault.vdb failed: %v", bErr)
							}
						}
					}
					if wErr := config.AtomicWriteFile(vaultDBPath, vbuf.Bytes(), 0o600); wErr != nil {
						log.Printf("tg.pullVFSSnapshots: write vault.vdb failed: %v", wErr)
					} else {
						res.VaultRestored = true
						res.VaultMsgID = vc.msgID
						if _, mErr := normalDB.ExecContext(runCtx, `INSERT OR REPLACE INTO meta (key, value) VALUES ('last_pulled_vault_msg_id', ?)`, strconv.FormatInt(vc.msgID, 10)); mErr != nil {
							log.Printf("tg.pullVFSSnapshots: meta last_pulled_vault_msg_id failed: %v", mErr)
						}
					}
				}
			}
		}

		seedKeep3Meta(runCtx, normalDB, "vfs_normal_snapshot_msg_ids", normalCands)
		seedKeep3Meta(runCtx, normalDB, "vfs_vault_snapshot_msg_ids", vaultCands)
		return nil
	})
	if runErr != nil {
		if tgerr.Is(runErr, "AUTH_KEY_DUPLICATED") || strings.Contains(runErr.Error(), "AUTH_KEY_DUPLICATED") {
			return VFSPullResult{SkippedReason: "transient_auth_key_duplicated"}, nil
		}
		return res, fmt.Errorf("tg.pullVFSSnapshots: %w", runErr)
	}
	return res, nil
}

