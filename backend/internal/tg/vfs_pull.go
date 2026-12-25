package tg

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/gotd/td/telegram/downloader"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

// VFSPullResult reports the outcome of pulling the latest remote VFS snapshots from #VFS-Index-Backups.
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

// PullLatestVFSSnapshots downloads the newest non-empty normal_vfs.db.zst and vault_vfs.vdb
// from #VFS-Index-Backups and restores them while preserving local channel/topic metadata.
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
	topicVFSID := b.metaInt(ctx, MetaTopicVFSID)
	if chID <= 0 || topicVFSID <= 0 {
		return VFSPullResult{SkippedReason: "no_channel"}, nil
	}
	apiID, apiHash, err := b.sessionCreds()
	if err != nil {
		return VFSPullResult{SkippedReason: "no_session"}, err
	}

	var normalCands, vaultCands, headerCands []snapCandidate
	var res VFSPullResult
	client := b.newClient(apiID, apiHash)
	runErr := client.Run(ctx, func(runCtx context.Context) error {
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
		replies, rErr := client.API().MessagesGetReplies(runCtx, &tg.MessagesGetRepliesRequest{
			Peer:  peer,
			MsgID: int(topicVFSID),
			Limit: 40,
		})
		if rErr != nil {
			return rErr
		}
		var msgs []tg.MessageClass
		switch rr := replies.(type) {
		case *tg.MessagesChannelMessages:
			msgs = rr.Messages
		case *tg.MessagesMessages:
			msgs = rr.Messages
		case *tg.MessagesMessagesSlice:
			msgs = rr.Messages
		}
		if len(msgs) == 0 {
			msgs = fetchChannelHistoryFallback(runCtx, client.API(), peer)
		}
		for _, mc := range msgs {
			m, ok := mc.(*tg.Message)
			if !ok || m.Media == nil {
				continue
			}
			md, ok := m.Media.(*tg.MessageMediaDocument)
			if !ok || md.Document == nil {
				continue
			}
			doc, ok := md.Document.(*tg.Document)
			if !ok {
				continue
			}
			var fname string
			for _, attr := range doc.Attributes {
				if fa, ok := attr.(*tg.DocumentAttributeFilename); ok {
					fname = fa.FileName
					break
				}
			}
			switch fname {
			case "normal_vfs.db.zst":
				normalCands = append(normalCands, snapCandidate{msgID: int64(m.ID), doc: doc})
			case "vault_vfs.vdb":
				vaultCands = append(vaultCands, snapCandidate{msgID: int64(m.ID), doc: doc})
			case "vault_header.json":
				headerCands = append(headerCands, snapCandidate{msgID: int64(m.ID), doc: doc})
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
			_, _ = normalDB.ExecContext(runCtx, `INSERT OR REPLACE INTO meta (key, value) VALUES ('last_pulled_normal_msg_id', ?)`, strconv.FormatInt(cand.msgID, 10))
			if restored > 0 {
				_, _ = normalDB.ExecContext(runCtx, `INSERT OR REPLACE INTO meta (key, value) VALUES ('has_ever_synced_non_empty', '1')`)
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
				hloc := &tg.InputDocumentFileLocation{
					ID:            hc.doc.ID,
					AccessHash:    hc.doc.AccessHash,
					FileReference: hc.doc.FileReference,
				}
				if _, dErr := dl.Download(client.API(), hloc).Stream(runCtx, &hbuf); dErr == nil && hbuf.Len() > 0 {
					tmpH := vhPath + ".tmp"
					if wErr := os.WriteFile(tmpH, hbuf.Bytes(), 0o600); wErr == nil {
						if os.Rename(tmpH, vhPath) == nil {
							res.VaultHeaderRestored = true
							_, _ = normalDB.ExecContext(runCtx, `INSERT OR REPLACE INTO meta (key, value) VALUES ('last_pulled_vault_header_msg_id', ?)`, strconv.FormatInt(hc.msgID, 10))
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
				loc := &tg.InputDocumentFileLocation{
					ID:            vc.doc.ID,
					AccessHash:    vc.doc.AccessHash,
					FileReference: vc.doc.FileReference,
				}
				if _, dErr := dl.Download(client.API(), loc).Stream(runCtx, &vbuf); dErr == nil && vbuf.Len() > 0 {
					tmp := vaultDBPath + ".tmp"
					if wErr := os.WriteFile(tmp, vbuf.Bytes(), 0o600); wErr == nil {
						if os.Rename(tmp, vaultDBPath) == nil {
							res.VaultRestored = true
							res.VaultMsgID = vc.msgID
							_, _ = normalDB.ExecContext(runCtx, `INSERT OR REPLACE INTO meta (key, value) VALUES ('last_pulled_vault_msg_id', ?)`, strconv.FormatInt(vc.msgID, 10))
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
		return res, fmt.Errorf("tg.pullVFSSnapshots: %w", runErr)
	}
	return res, nil
}

func countUserNodes(ctx context.Context, db *sql.DB) int {
	var n int
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE id != 'root'`).Scan(&n)
	return n
}

func writeTempSQLiteAndCount(ctx context.Context, raw []byte) (int, string, error) {
	f, err := os.CreateTemp("", "ad-pull-*.db")
	if err != nil {
		return 0, "", err
	}
	tmpPath := f.Name()
	if _, err := f.Write(raw); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return 0, "", err
	}
	_ = f.Close()
	src, err := sql.Open("sqlite", tmpPath)
	if err != nil {
		_ = os.Remove(tmpPath)
		return 0, "", err
	}
	defer func() { _ = src.Close() }()
	return countUserNodes(ctx, src), tmpPath, nil
}

func restoreNormalSnapshot(ctx context.Context, dst *sql.DB, srcPath string) (int, error) {
	_, _ = dst.ExecContext(ctx, `DETACH DATABASE src;`)
	_, _ = dst.ExecContext(ctx, `PRAGMA foreign_keys = OFF;`)
	if _, err := dst.ExecContext(ctx, `ATTACH DATABASE ? AS src;`, srcPath); err != nil {
		_, _ = dst.ExecContext(context.Background(), `PRAGMA foreign_keys = ON;`)
		return 0, err
	}
	var tx *sql.Tx
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
		_, _ = dst.ExecContext(context.Background(), `DETACH DATABASE src;`)
		_, _ = dst.ExecContext(context.Background(), `PRAGMA foreign_keys = ON;`)
	}()

	var err error
	tx, err = dst.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	var localDirty string
	_ = tx.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'dirty_normal'`).Scan(&localDirty)
	var existingLocal int
	_ = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE id != 'root'`).Scan(&existingLocal)

	if localDirty == "1" || existingLocal > 0 {
		// Finding #3: Safe LWW row-by-row merge by updated_at — never wipe unsent local edits.
		if err = mergeTableBlobs(ctx, tx); err != nil { return 0, err }
		if err = mergeTableNodes(ctx, tx); err != nil { return 0, err }
	} else {
		for _, q := range []string{
			`DELETE FROM nodes WHERE id != 'root'`,
			`DELETE FROM blobs`,
		} {
			if _, err = tx.ExecContext(ctx, q); err != nil {
				return 0, err
			}
		}
		if err = copyTableByCommonColumns(ctx, tx, "blobs"); err != nil { return 0, err }
		if err = copyTableByCommonColumns(ctx, tx, "nodes"); err != nil { return 0, err }
	}
	if _, err = tx.ExecContext(ctx, `INSERT OR REPLACE INTO meta SELECT key, value FROM src.meta WHERE key LIKE 'folder_color_%' OR key LIKE 'vault_%'`); err != nil { return 0, err }
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	tx = nil
	return countUserNodes(ctx, dst), nil
}

func seedKeep3Meta(ctx context.Context, db *sql.DB, key string, cands []snapCandidate) {
	if len(cands) == 0 {
		return
	}
	limit := min(3, len(cands))
	parts := make([]string, 0, limit)
	for i := 0; i < limit; i++ {
		parts = append(parts, strconv.FormatInt(cands[i].msgID, 10))
	}
	_, _ = db.ExecContext(ctx, `INSERT OR REPLACE INTO meta (key, value) VALUES (?, ?)`, key, strings.Join(parts, ","))
}
