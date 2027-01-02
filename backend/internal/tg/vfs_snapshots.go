package tg

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/downloader"
	"github.com/gotd/td/tg"
	"github.com/krrish1411/aerodrive/backend/internal/config"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

// RemoteSnapshotInfo describes a single restorable Time-Machine snapshot stored in Telegram.
type RemoteSnapshotInfo struct {
	MsgID     int64  `json:"msg_id"`
	Drive     string `json:"drive"`
	Tier      string `json:"tier"`
	FileName  string `json:"file_name"`
	SizeBytes int64  `json:"size_bytes"`
	CreatedAt int64  `json:"created_at"`
}

// ListRemoteSnapshots scans #Normal-VFS-Backups or #Vault-VFS-Backups (limit 100)
// and returns recognized snapshots sorted newest-first.
func (b *GotdBlobStore) ListRemoteSnapshots(ctx context.Context, drive string) ([]RemoteSnapshotInfo, error) {
	if drive != "vault" {
		drive = "normal"
	}
	chID := b.metaInt(ctx, MetaStorageChannelID)
	topicKey := MetaTopicNormalVFSID
	if drive == "vault" {
		topicKey = MetaTopicVaultVFSID
	}
	topicID := b.metaInt(ctx, topicKey)
	if chID <= 0 || topicID <= 0 {
		return []RemoteSnapshotInfo{}, nil
	}

	var out []RemoteSnapshotInfo
	err := b.runWithUserClient(ctx, func(runCtx context.Context, client *telegram.Client) error {
		peer, pErr := resolveChannelInputPeerWithMeta(runCtx, client.API(), b.metaDB, chID)
		if pErr != nil {
			return pErr
		}
		msgs, rErr := fetchTopicDocumentsPaginated(runCtx, client.API(), peer, topicID, 0)
		if rErr != nil {
			return rErr
		}
		for _, mc := range msgs {
			m, ok := mc.(*tg.Message)
			if !ok {
				continue
			}
			doc := extractTGDocument(m)
			if doc == nil {
				continue
			}
			fname := strings.TrimSpace(extractDocFileName(doc))
			drv, tier, ok := vfs.ClassifySnapshotFilename(fname)
			if !ok || drv != drive {
				continue
			}
			out = append(out, RemoteSnapshotInfo{
				MsgID:     int64(m.ID),
				Drive:     drv,
				Tier:      tier,
				FileName:  fname,
				SizeBytes: doc.Size,
				CreatedAt: int64(m.Date),
			})
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("tg.listRemoteSnapshots: %w", err)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt != out[j].CreatedAt {
			return out[i].CreatedAt > out[j].CreatedAt
		}
		return out[i].MsgID > out[j].MsgID
	})
	if out == nil {
		out = []RemoteSnapshotInfo{}
	}
	return out, nil
}

// RestoreRemoteSnapshotByMsgID downloads and restores a specific snapshot message by ID.
func (b *GotdBlobStore) RestoreRemoteSnapshotByMsgID(
	ctx context.Context,
	drive string,
	msgID int64,
	normalDB *sql.DB,
	vaultDBPath string,
	vaultUnlocked bool,
) (int, error) {
	if drive != "vault" {
		drive = "normal"
	}
	if msgID <= 0 {
		return 0, errors.New("tg.restoreSnapshot: invalid msg_id")
	}
	if drive == "vault" && b.isVaultUnlockedLive(vaultUnlocked) {
		return 0, errors.New("tg.restoreSnapshot: lock Vault before restoring an encrypted Vault snapshot")
	}
	release, ok := b.tryAcquirePull()
	if !ok {
		return 0, ErrPullInProgress
	}
	defer release()
	chID := b.metaInt(ctx, MetaStorageChannelID)
	if chID <= 0 {
		return 0, errors.New("tg.restoreSnapshot: storage channel not configured")
	}

	var restored int
	err := b.runWithUserClient(ctx, func(runCtx context.Context, client *telegram.Client) error {
		ch, pErr := resolveInputChannelWithMeta(runCtx, client.API(), b.metaDB, chID)
		if pErr != nil {
			return pErr
		}
		res, mErr := client.API().ChannelsGetMessages(runCtx, &tg.ChannelsGetMessagesRequest{
			Channel: ch,
			ID:      []tg.InputMessageClass{&tg.InputMessageID{ID: int(msgID)}},
		})
		if mErr != nil {
			return mErr
		}
		var doc *tg.Document
		for _, mc := range extractTGMessageClasses(res) {
			if m, ok := mc.(*tg.Message); ok && int64(m.ID) == msgID {
				doc = extractTGDocument(m)
				break
			}
		}
		if doc == nil {
			return fmt.Errorf("snapshot message %d not found", msgID)
		}
		if doc.Size <= 0 || doc.Size > maxVFSSnapshotBytes {
			return fmt.Errorf("snapshot message %d has invalid size %d", msgID, doc.Size)
		}
		var buf bytes.Buffer
		loc := &tg.InputDocumentFileLocation{
			ID:            doc.ID,
			AccessHash:    doc.AccessHash,
			FileReference: doc.FileReference,
		}
		if _, dErr := downloader.NewDownloader().Download(client.API(), loc).Stream(runCtx, &buf); dErr != nil {
			return dErr
		}
		if drive == "vault" {
			if vaultDBPath == "" {
				return errors.New("vault db path not configured")
			}
			vb := buf.Bytes()
			if int64(len(vb)) != doc.Size || vfs.ValidateVaultVDBEnvelope(vb) != nil {
				return fmt.Errorf("downloaded vault snapshot invalid envelope or size (%d/%d bytes); aborting restore", len(vb), doc.Size)
			}
			if b.isVaultUnlockedLive(vaultUnlocked) {
				return errors.New("vault was unlocked during restore; aborting overwrite")
			}
			if prev, rErr := os.ReadFile(vaultDBPath); rErr == nil && len(prev) > 0 {
				if bErr := config.AtomicWriteFile(vaultDBPath+".bak", prev, 0o600); bErr != nil {
					return fmt.Errorf("backup vault db before restore: %w", bErr)
				}
			}
			if wErr := config.AtomicWriteFile(vaultDBPath, vb, 0o600); wErr != nil {
				return wErr
			}
			if normalDB != nil {
				_, _ = normalDB.ExecContext(runCtx, `INSERT OR REPLACE INTO meta (key, value) VALUES ('last_pulled_vault_msg_id', ?)`, strconv.FormatInt(msgID, 10))
				_, _ = normalDB.ExecContext(runCtx, `INSERT OR REPLACE INTO meta (key, value) VALUES ('restore_override_vault', '1')`)
			}
			restored = 1
			return nil
		}
		if normalDB == nil {
			return errors.New("normal db not configured")
		}
		rawDB, zErr := vfs.DecompressSnapshot(buf.Bytes())
		if zErr != nil {
			return zErr
		}
		_, tmpPath, tErr := writeTempSQLiteAndCount(runCtx, rawDB)
		if tErr != nil {
			return tErr
		}
		defer func() { _ = os.Remove(tmpPath) }()
		n, rsErr := replaceNormalSnapshotFull(runCtx, normalDB, tmpPath, map[string]string{
			"last_pulled_normal_msg_id": strconv.FormatInt(msgID, 10),
			"dirty_normal":              "1",
			"restore_override_normal":   "1",
		})
		if rsErr != nil {
			return rsErr
		}
		restored = n
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("tg.restoreSnapshot: %w", err)
	}
	return restored, nil
}

// ProbeChannelHasFiles checks (Limit: 20) whether #Normal-Drive or #Encrypted-Vault contain any document files.
func (b *GotdBlobStore) ProbeChannelHasFiles(ctx context.Context) (hasNormal bool, hasVault bool, err error) {
	chID := b.metaInt(ctx, MetaStorageChannelID)
	normalTopic := b.metaInt(ctx, MetaTopicNormalID)
	vaultTopic := b.metaInt(ctx, MetaTopicVaultID)
	if chID <= 0 || (normalTopic <= 0 && vaultTopic <= 0) {
		return false, false, nil
	}
	err = b.runWithUserClient(ctx, func(runCtx context.Context, client *telegram.Client) error {
		peer, pErr := resolveChannelInputPeerWithMeta(runCtx, client.API(), b.metaDB, chID)
		if pErr != nil {
			return pErr
		}
		probe := func(topicID int64) (bool, error) {
			if topicID <= 0 {
				return false, nil
			}
			var replies tg.MessagesMessagesClass
			rErr := withFloodWaitRetry(runCtx, func() error {
				var e error
				replies, e = client.API().MessagesGetReplies(runCtx, &tg.MessagesGetRepliesRequest{
					Peer:  peer,
					MsgID: int(topicID),
					Limit: 20,
				})
				return e
			})
			if rErr != nil {
				return false, rErr
			}
			for _, mc := range extractTGMessageClasses(replies) {
				if m, ok := mc.(*tg.Message); ok && extractTGDocument(m) != nil {
					return true, nil
				}
			}
			return false, nil
		}
		var nErr, vErr error
		hasNormal, nErr = probe(normalTopic)
		if nErr != nil {
			return nErr
		}
		hasVault, vErr = probe(vaultTopic)
		return vErr
	})
	if err != nil {
		return false, false, fmt.Errorf("tg.probeChannelHasFiles: %w", err)
	}
	return hasNormal, hasVault, nil
}
