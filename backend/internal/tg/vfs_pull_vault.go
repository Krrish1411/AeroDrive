package tg

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"log"
	"os"
	"strconv"

	"github.com/gotd/td/telegram/downloader"
	"github.com/gotd/td/tg"
	"github.com/krrish1411/aerodrive/backend/internal/config"
)

var vaultVDBMagic = []byte("ADVD_V1\x00")

func fetchTopicMessagesPaginated(ctx context.Context, api *tg.Client, peer *tg.InputPeerChannel, topicID int64, maxPages int) ([]tg.MessageClass, error) {
	if topicID <= 0 {
		return nil, nil
	}
	if maxPages <= 0 {
		maxPages = 5
	}
	var all []tg.MessageClass
	offsetID := 0
	for page := 0; page < maxPages; page++ {
		var replies tg.MessagesMessagesClass
		err := withFloodWaitRetry(ctx, func() error {
			var e error
			replies, e = api.MessagesGetReplies(ctx, &tg.MessagesGetRepliesRequest{
				Peer:     peer,
				MsgID:    int(topicID),
				OffsetID: offsetID,
				Limit:    100,
			})
			return e
		})
		if err != nil {
			if page == 0 {
				return nil, err
			}
			return nil, fmt.Errorf("tg.fetchTopicMessagesPaginated: topic %d page %d failed: %w", topicID, page, err)
		}
		msgs := extractTGMessageClasses(replies)
		if len(msgs) == 0 {
			break
		}
		all = append(all, msgs...)
		minID := 0
		for _, mc := range msgs {
			if m, ok := mc.(*tg.Message); ok && (minID == 0 || m.ID < minID) {
				minID = m.ID
			}
		}
		if len(msgs) < 100 || minID <= 0 || minID == offsetID {
			break
		}
		offsetID = minID
	}
	return all, nil
}

func fetchTopicDocumentsPaginated(ctx context.Context, api *tg.Client, peer *tg.InputPeerChannel, topicID int64, maxPages int) ([]tg.MessageClass, error) {
	msgs, _, err := fetchTopicDocumentsPaginatedChecked(ctx, api, peer, topicID, maxPages)
	return msgs, err
}

func fetchTopicDocumentsPaginatedChecked(ctx context.Context, api *tg.Client, peer *tg.InputPeerChannel, topicID int64, maxPages int) ([]tg.MessageClass, bool, error) {
	if topicID <= 0 {
		return nil, false, nil
	}
	if maxPages <= 0 {
		maxPages = 50 // up to 5,000 document messages
	}
	var all []tg.MessageClass
	offsetID := 0
	const pageSize = 100
	truncated := false
	for page := 0; page < maxPages; page++ {
		var res tg.MessagesMessagesClass
		err := withFloodWaitRetry(ctx, func() error {
			var e error
			res, e = api.MessagesSearch(ctx, &tg.MessagesSearchRequest{
				Peer:     peer,
				Q:        "",
				Filter:   &tg.InputMessagesFilterDocument{},
				TopMsgID: int(topicID),
				OffsetID: offsetID,
				Limit:    pageSize,
			})
			return e
		})
		if err != nil {
			if page == 0 {
				return nil, false, err
			}
			return nil, false, fmt.Errorf("tg.fetchTopicDocs page %d: %w", page, err)
		}
		msgs := extractTGMessageClasses(res)
		if len(msgs) == 0 {
			break
		}
		all = append(all, msgs...)
		minID := 0
		for _, mc := range msgs {
			if m, ok := mc.(*tg.Message); ok && (minID == 0 || m.ID < minID) {
				minID = m.ID
			}
		}
		if len(msgs) < pageSize || minID <= 0 || minID == offsetID {
			break
		}
		if page == maxPages-1 {
			truncated = true
		}
		offsetID = minID
	}
	if truncated {
		log.Printf("aerodrive: WARN topic %d hit maxPages=%d cap (%d docs)", topicID, maxPages, len(all))
	}
	return all, truncated, nil
}

func pullValidVaultSnapshot(
	ctx context.Context,
	api *tg.Client,
	dl *downloader.Downloader,
	normalDB *sql.DB,
	vaultDBPath string,
	vaultMissing bool,
	lastPulledVault int64,
	vaultCands []snapCandidate,
) (restored bool, msgID int64) {
	for _, vc := range vaultCands {
		if (!vaultMissing && vc.msgID <= lastPulledVault) || vc.doc.Size <= 0 || vc.doc.Size > maxVFSSnapshotBytes {
			continue
		}
		var vbuf bytes.Buffer
		loc := &tg.InputDocumentFileLocation{ID: vc.doc.ID, AccessHash: vc.doc.AccessHash, FileReference: vc.doc.FileReference}
		if _, dErr := dl.Download(api, loc).Stream(ctx, &vbuf); dErr != nil {
			log.Printf("tg.pullValidVaultSnapshot: download vault.vdb (msg %d) failed: %v", vc.msgID, dErr)
			continue
		}
		data := vbuf.Bytes()
		if int64(len(data)) != vc.doc.Size || len(data) < 64 || !bytes.HasPrefix(data, vaultVDBMagic) {
			log.Printf("tg.pullValidVaultSnapshot: invalid vault.vdb magic/size (msg %d, got %d want %d bytes); trying older candidate", vc.msgID, len(data), vc.doc.Size)
			continue
		}
		if !vaultMissing {
			if prev, rErr := os.ReadFile(vaultDBPath); rErr == nil && len(prev) > 0 {
				if bErr := config.AtomicWriteFile(vaultDBPath+".bak", prev, 0o600); bErr != nil {
					log.Printf("tg.pullValidVaultSnapshot: backup vault.vdb failed: %v", bErr)
				}
			}
		}
		if wErr := config.AtomicWriteFile(vaultDBPath, data, 0o600); wErr != nil {
			log.Printf("tg.pullValidVaultSnapshot: write vault.vdb failed: %v", wErr)
			return false, 0
		}
		if _, mErr := normalDB.ExecContext(ctx, `INSERT OR REPLACE INTO meta (key, value) VALUES ('last_pulled_vault_msg_id', ?)`, strconv.FormatInt(vc.msgID, 10)); mErr != nil {
			log.Printf("tg.pullValidVaultSnapshot: meta last_pulled_vault_msg_id failed: %v", mErr)
		}
		return true, vc.msgID
	}
	return false, 0
}
