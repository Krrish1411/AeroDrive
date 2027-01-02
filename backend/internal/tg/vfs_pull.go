package tg

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/downloader"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"github.com/krrish1411/aerodrive/backend/internal/config"
	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/syncer"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

// VFSPullResult reports the outcome of pulling the latest remote VFS snapshots from
// #Normal-VFS-Backups and #Vault-VFS-Backups.
type VFSPullResult struct {
	RestoredNodes       int               `json:"restored_nodes"`
	VaultRestored       bool              `json:"vault_restored"`
	VaultHeaderRestored bool              `json:"vault_header_restored,omitempty"`
	NormalMsgID         int64             `json:"normal_msg_id"`
	VaultMsgID          int64             `json:"vault_msg_id"`
	ChannelMissing      bool              `json:"channel_missing,omitempty"`
	RemoteEmptyMismatch bool              `json:"remote_empty_mismatch,omitempty"`
	SkippedReason       string            `json:"skipped_reason,omitempty"`
	Conflicts           []syncer.Conflict `json:"-"`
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

// ErrPullInProgress is returned when another snapshot pull or restore is already running.
var ErrPullInProgress = errors.New("ERR_PULL_IN_PROGRESS")

func isValidVaultHeaderJSON(raw []byte) bool {
	if len(raw) == 0 || len(raw) > 256*1024 {
		return false
	}
	var hdr crypto.VaultHeader
	if err := json.Unmarshal(raw, &hdr); err != nil {
		return false
	}
	return hdr.PWSalt != "" && hdr.PWWrappedMK != "" && hdr.SeedSalt != "" && hdr.SeedWrappedMK != ""
}

// PullLatestVFSSnapshots downloads the newest non-empty normal snapshot from #Normal-VFS-Backups
// and vault snapshot + vault_header.json from #Vault-VFS-Backups while preserving local channel metadata.
func (b *GotdBlobStore) PullLatestVFSSnapshots(
	ctx context.Context,
	normalDB *sql.DB,
	vaultDBPath string,
	vaultUnlocked bool,
) (VFSPullResult, error) {
	release, ok := b.tryAcquirePull()
	if !ok {
		return VFSPullResult{SkippedReason: "pull_in_progress"}, ErrPullInProgress
	}
	defer release()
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
	runErr := b.runWithUserClient(ctx, func(runCtx context.Context, client *telegram.Client) error {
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
		normalMsgs, nTrunc, nErr := fetchTopicDocumentsPaginatedChecked(runCtx, client.API(), peer, normalTopicVFSID, 0)
		if nErr != nil {
			nErr = b.handleTopicError(runCtx, MetaTopicNormalVFSID, nErr)
			if isChannelDeletedErr(nErr) {
				res.ChannelMissing = true
				res.SkippedReason = "channel_missing"
				return nil
			}
			return nErr
		}
		if nTrunc {
			log.Printf("tg.pullVFSSnapshots: normal VFS topic scan truncated at page cap")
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
			vaultMsgs, vTrunc, vErr := fetchTopicDocumentsPaginatedChecked(runCtx, client.API(), peer, vaultTopicVFSID, 0)
			if vErr != nil {
				vErr = b.handleTopicError(runCtx, MetaTopicVaultVFSID, vErr)
				if isChannelDeletedErr(vErr) {
					log.Printf("tg.pullVFSSnapshots: vault topic unavailable: %v", vErr)
				} else {
					return fmt.Errorf("fetch vault topic documents: %w", vErr)
				}
			} else if vTrunc {
				log.Printf("tg.pullVFSSnapshots: vault VFS topic scan truncated at page cap")
			}
			for _, mc := range vaultMsgs {
				m, ok := mc.(*tg.Message)
				if !ok {
					continue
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
		}

		sort.Slice(normalCands, func(i, j int) bool { return normalCands[i].msgID > normalCands[j].msgID })
		sort.Slice(vaultCands, func(i, j int) bool { return vaultCands[i].msgID > vaultCands[j].msgID })
		sort.Slice(headerCands, func(i, j int) bool { return headerCands[i].msgID > headerCands[j].msgID })

		dl := downloader.NewDownloader()
		localCount := countUserNodes(runCtx, normalDB)
		lastPulledNormal := b.metaInt(runCtx, "last_pulled_normal_msg_id")

		force := isForcePull(ctx)
		restoreOverrideNormal := b.metaInt(runCtx, "restore_override_normal") == 1
		if len(normalCands) == 0 && localCount > 0 && b.metaInt(runCtx, "has_ever_synced_non_empty") == 1 {
			res.RemoteEmptyMismatch = true
		}
		if shouldSkipNormalPull(force, restoreOverrideNormal) {
			normalCands = nil
		}
		var lastNormalErr error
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
				lastNormalErr = dErr
				continue
			}
			rawDB, zErr := vfs.DecompressSnapshot(buf.Bytes())
			if zErr != nil {
				lastNormalErr = zErr
				continue
			}
			nCount, tmpPath, tErr := writeTempSQLiteAndCount(runCtx, rawDB)
			if tErr != nil {
				lastNormalErr = tErr
				continue
			}
			if nCount == 0 && idx < len(normalCands)-1 {
				_ = os.Remove(tmpPath)
				continue
			}
			restored, conflicts, rsErr := restoreNormalSnapshotWithConflicts(runCtx, normalDB, tmpPath)
			_ = os.Remove(tmpPath)
			if rsErr != nil {
				log.Printf("tg.pullVFSSnapshots: skipping invalid normal snapshot msg %d: %v", cand.msgID, rsErr)
				lastNormalErr = rsErr
				continue
			}
			lastNormalErr = nil
			res.RestoredNodes = restored
			res.NormalMsgID = cand.msgID
			res.Conflicts = append(res.Conflicts, conflicts...)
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
		if lastNormalErr != nil {
			return lastNormalErr
		}

		dirtyVault := b.metaInt(runCtx, "dirty_vault") == 1
		restoreOverrideVault := b.metaInt(runCtx, "restore_override_vault") == 1
		if vaultDBPath != "" && len(headerCands) > 0 {
			vhPath := filepath.Join(filepath.Dir(vaultDBPath), "vault_header.json")
			_, vhStatErr := os.Stat(vhPath)
			vhMissing := os.IsNotExist(vhStatErr)
			lastPulledHeader := b.metaInt(runCtx, "last_pulled_vault_header_msg_id")
			hc := headerCands[0]
			if (vhMissing || (!vaultUnlocked && !dirtyVault && !restoreOverrideVault && hc.msgID > lastPulledHeader)) && hc.doc.Size <= 256*1024 {
				var hbuf bytes.Buffer
				hloc := &tg.InputDocumentFileLocation{ID: hc.doc.ID, AccessHash: hc.doc.AccessHash, FileReference: hc.doc.FileReference}
				if _, dErr := dl.Download(client.API(), hloc).Stream(runCtx, &hbuf); dErr != nil {
					log.Printf("tg.pullVFSSnapshots: download vault_header.json (msg %d) failed: %v", hc.msgID, dErr)
				} else if !isValidVaultHeaderJSON(hbuf.Bytes()) {
					log.Printf("tg.pullVFSSnapshots: downloaded vault_header.json (msg %d) failed validation; skipping", hc.msgID)
				} else if !b.isVaultUnlockedLive(vaultUnlocked) || vhMissing {
					if prev, rErr := os.ReadFile(vhPath); rErr == nil && len(prev) > 0 {
						_ = config.AtomicWriteFile(vhPath+".bak", prev, 0o600)
					}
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
		if shouldPullVaultSnapshot(b.isVaultUnlockedLive(vaultUnlocked), dirtyVault, restoreOverrideVault, len(vaultCands), vaultDBPath) {
			res.VaultRestored, res.VaultMsgID = pullValidVaultSnapshot(
				runCtx, client.API(), dl, normalDB, vaultDBPath, vaultMissing, lastPulledVault, vaultCands,
			)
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

