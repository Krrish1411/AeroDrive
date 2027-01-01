package main

import (
	"context"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/google/uuid"
	"github.com/zeebo/blake3"

	"github.com/krrish1411/aerodrive/backend/internal/tg"
)

type pcSyncUploadedPart struct {
	nodeID     string
	blobID     string
	chatID     int64
	topicID    int64
	msgID      int64
	plainBytes int64
	hashHex    string
	partIdx    int
}

// uploadAndCommitPCSyncMultipart splits files > pcSyncPartSize into bounded sections,
// computes per-part BLAKE3, uploads with 250ms throttled progress, rolls back all uploaded
// Telegram parts on any error, and commits all blobs + file + file_part rows atomically.
func uploadAndCommitPCSyncMultipart(
	ctx context.Context,
	db *sql.DB,
	localDB *sql.DB,
	blobStore *tg.GotdBlobStore,
	f *os.File,
	parentID, fileName, mimeType, cat, existingNodeID, existingBlobID string,
	totalSize int64,
	onTick func(done int64),
) (string, error) {
	var parts []pcSyncUploadedPart
	rollback := func() {
		byChat := make(map[int64][]int)
		for _, p := range parts {
			if p.chatID > 0 && p.msgID > 0 {
				byChat[p.chatID] = append(byChat[p.chatID], int(p.msgID))
			}
		}
		for chID, msgIDs := range byChat {
			dCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			if dErr := blobStore.DeleteMessages(dCtx, chID, msgIDs); dErr != nil && localDB != nil {
				now := time.Now().Unix()
				for _, mid := range msgIDs {
					_, _ = localDB.ExecContext(dCtx, `INSERT OR IGNORE INTO pending_tg_deletes (channel_id, message_id, created_at) VALUES (?, ?, ?)`, chID, int64(mid), now)
				}
			}
			cancel()
		}
	}

	var offset int64
	partIdx := 0
	for offset < totalSize {
		ln := min(pcSyncPartSize, totalSize-offset)
		srHash := io.NewSectionReader(f, offset, ln)
		h := blake3.New()
		if _, err := io.Copy(h, srHash); err != nil {
			rollback()
			return "", fmt.Errorf("pcsync.multipart: hash part %d: %w", partIdx, err)
		}
		hashHex := hex.EncodeToString(h.Sum(nil))

		srUp := io.NewSectionReader(f, offset, ln)
		base := offset
		pr := &pcSyncProgressReader{r: srUp, onTick: func(d int64) {
			if onTick != nil {
				onTick(base + d)
			}
		}}
		upCtx := tg.WithUploadMeta(ctx, fmt.Sprintf("%s.part%03d", fileName, partIdx), mimeType)
		blobID, chatID, topicID, msgID, err := blobStore.CommitVolume(upCtx, "individual", pr)
		if err != nil || blobID == "" {
			rollback()
			if err == nil {
				err = fmt.Errorf("empty blob id")
			}
			return "", fmt.Errorf("pcsync.multipart: upload part %d: %w", partIdx, err)
		}
		parts = append(parts, pcSyncUploadedPart{
			nodeID: uuid.NewString(), blobID: blobID, chatID: chatID, topicID: topicID,
			msgID: msgID, plainBytes: ln, hashHex: hashHex, partIdx: partIdx,
		})
		offset += ln
		partIdx++
	}

	primaryNodeID := parts[0].nodeID
	partGrpID := uuid.NewString()
	now := time.Now().Unix()

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		rollback()
		return "", err
	}
	defer func() { _ = tx.Rollback() }()

	for _, p := range parts {
		// Use 'file_part' so identical chunks never collide with idx_blobs_dedup (kind='individual').
		if _, err := tx.ExecContext(ctx, `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, blake3_hash, ref_count, dead_bytes, is_encrypted, created_at)
VALUES (?, 'file_part', ?, ?, ?, ?, ?, 1, 0, 0, ?)`,
			p.blobID, p.chatID, p.topicID, p.msgID, p.plainBytes, p.hashHex, now); err != nil {
			rollback()
			return "", err
		}
	}
	var supersededBlobs []string
	if existingNodeID != "" {
		if bRows, bErr := tx.QueryContext(ctx, `
SELECT COALESCE(blob_id, '') FROM nodes
WHERE part_group_id IN (SELECT part_group_id FROM nodes WHERE id = ? AND part_group_id IS NOT NULL AND part_group_id != '') AND id != ?`,
			existingNodeID, existingNodeID); bErr == nil {
			for bRows.Next() {
				var bid string
				if bRows.Scan(&bid) == nil && bid != "" {
					supersededBlobs = append(supersededBlobs, bid)
				}
			}
			_ = bRows.Close()
		}
		if existingBlobID != "" {
			supersededBlobs = append(supersededBlobs, existingBlobID)
		}
		if _, err := tx.ExecContext(ctx, `
DELETE FROM nodes WHERE part_group_id IN (SELECT part_group_id FROM nodes WHERE id = ? AND part_group_id IS NOT NULL AND part_group_id != '') AND id != ?`,
			existingNodeID, existingNodeID); err != nil {
			rollback()
			return "", err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM nodes WHERE id = ?`, existingNodeID); err != nil {
			rollback()
			return "", err
		}
	}
	p0 := parts[0]
	if _, err := tx.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, zip_comp_size, part_index, part_group_id, thumb_size, is_trashed, created_at, updated_at)
VALUES (?, ?, ?, 'file', ?, ?, ?, ?, ?, 0, ?, 0, 0, ?, ?)`,
		primaryNodeID, parentID, fileName, mimeType, cat, totalSize, p0.blobID, p0.plainBytes, partGrpID, now, now); err != nil {
		rollback()
		return "", err
	}
	for _, p := range parts[1:] {
		if _, err := tx.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, part_index, part_group_id, is_trashed, created_at, updated_at)
VALUES (?, ?, ?, 'file_part', ?, ?, ?, ?, ?, ?, 0, ?, ?)`,
			p.nodeID, parentID, fileName, mimeType, cat, p.plainBytes, p.blobID, p.partIdx, partGrpID, now, now); err != nil {
			rollback()
			return "", err
		}
	}
	if err := tx.Commit(); err != nil {
		rollback()
		return "", err
	}
	for _, bid := range supersededBlobs {
		_, _ = db.ExecContext(ctx, `UPDATE blobs SET ref_count = (SELECT COUNT(*) FROM nodes WHERE blob_id = ?) WHERE id = ?`, bid, bid)
		enqueueOrphanOrSupersededBlob(ctx, db, localDB, bid)
	}
	return primaryNodeID, nil
}
