package api

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/tg"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

const (
	splitPartBytes   = int64(1900 * 1024 * 1024) // 1.9 GB per part (safe below Telegram 2 GB limit + ADVC overhead)
	partStallTimeout = 5 * time.Minute
)

type multiPartUploadReq struct {
	drive     string
	parentID  string
	fileName  string
	mimeType  string
	cat       string
	jobID     string
	totalSize int64
	db        *sql.DB
	src       io.Reader
	vaultMK   []byte
	thumbWebP []byte
}

type uploadedPartInfo struct {
	nodeID     string
	blobID     string
	chatID     int64
	topicID    int64
	msgID      int64
	plainBytes int64
	partIdx    int
}

func (s *Server) uploadMultiPartStream(ctx context.Context, req multiPartUploadReq) (string, error) {
	if s.commitVol == nil {
		return "", errors.New("storage channel not configured")
	}
	partsTotal := 2
	if req.totalSize > 0 {
		partsTotal = int((req.totalSize + splitPartBytes - 1) / splitPartBytes)
		if partsTotal < 2 {
			partsTotal = 2
		}
	}
	primaryNodeID := uuid.NewString()
	partGrpID := uuid.NewString()
	buffered := bufio.NewReaderSize(req.src, 256*1024)
	blobKind := "individual"
	isEnc := 0
	if req.drive == "vault" {
		blobKind = "vault_volume"
		isEnc = 1
	}

	var uploaded []uploadedPartInfo
	rollback := func() {
		refs := make([]vfs.TelegramBlobRef, 0, len(uploaded))
		for _, p := range uploaded {
			if p.chatID != 0 && p.msgID > 0 {
				refs = append(refs, vfs.TelegramBlobRef{ChannelID: p.chatID, MessageID: p.msgID})
			}
		}
		if len(refs) > 0 {
			s.deleteTelegramBlobs(context.Background(), refs)
		}
	}

	var cumDone int64
	var lastVaultTouch time.Time
	for partIdx := 0; ; partIdx++ {
		if ctx.Err() != nil {
			rollback()
			return "", ctx.Err()
		}
		if _, peekErr := buffered.Peek(1); peekErr != nil {
			if errors.Is(peekErr, io.EOF) {
				break
			}
			rollback()
			return "", peekErr
		}

		partNodeID := primaryNodeID
		nodeType := "file"
		if partIdx > 0 {
			partNodeID = uuid.NewString()
			nodeType = "file_part"
		}
		partExpected := splitPartBytes
		if req.totalSize > 0 && req.totalSize-cumDone < partExpected {
			partExpected = req.totalSize - cumDone
		}

		var lastActivity atomic.Int64
		lastActivity.Store(time.Now().UnixNano())
		var isPaused atomic.Bool
		counter := &countingReader{
			r: io.LimitReader(buffered, splitPartBytes),
			waitPaused: func() error {
				isPaused.Store(true)
				err := s.pauseWaitFunc(ctx, req.jobID, req.fileName, req.drive, "upload", req.totalSize)()
				isPaused.Store(false)
				lastActivity.Store(time.Now().UnixNano())
				return err
			},
			onTick: func(partDone int64, speedBps int64) {
				lastActivity.Store(time.Now().UnixNano())
				if req.drive == "vault" && s.vaultHolder != nil && time.Since(lastVaultTouch) >= 10*time.Second {
					lastVaultTouch = time.Now()
					s.vaultHolder.Touch()
				}
				if req.jobID == "" {
					return
				}
				var ms runtime.MemStats
				runtime.ReadMemStats(&ms)
				s.hub.Broadcast("transfer.progress", map[string]any{
					"job_id": req.jobID, "name": req.fileName, "drive": req.drive,
					"direction": "upload", "bytes_done": cumDone + partDone, "bytes_total": req.totalSize,
					"speed_bps": speedBps, "ram_used_bytes": ms.HeapAlloc,
					"parts_done": partIdx, "parts_total": partsTotal,
					"phase": "uploading", "status": "running",
				})
			},
		}

		var partSrc io.Reader = counter
		if req.drive == "vault" {
			encReader, encErr := crypto.NewADVCEncryptReader(counter, req.vaultMK)
			if encErr != nil {
				rollback()
				return "", encErr
			}
			partSrc = encReader
		}

		partFileName := fmt.Sprintf("%s.part%03d", req.fileName, partIdx+1)
		if partIdx == 0 {
			partFileName = req.fileName
		}

		var bID string
		var cID, tID, mID int64
		var cErr error
		for attempt := 0; attempt < 3; attempt++ {
			partCtx, stopWD := startPartStallWatchdog(ctx, &lastActivity, &isPaused, partStallTimeout)
			upCtx := tg.WithUploadMeta(partCtx, partFileName, req.mimeType)
			upCtx = attachNodeUploadCaption(upCtx, req.db, req.drive, req.vaultMK, tg.CaptionMeta{
				NodeID: partNodeID, ParentID: req.parentID, Name: req.fileName,
				NodeType: nodeType, MimeType: req.mimeType, Size: partExpected,
				PartIdx: partIdx + 1, PartTot: partsTotal, PartGrp: partGrpID,
			})
			bID, cID, tID, mID, cErr = s.commitVol(upCtx, blobKind, partSrc)
			stopWD()
			if cErr == nil || ctx.Err() != nil || counter.n > 0 || attempt == 2 {
				break
			}
			time.Sleep(time.Duration(attempt+1) * 2 * time.Second)
		}
		if cErr != nil || ctx.Err() != nil {
			if cID != 0 && mID > 0 {
				s.deleteTelegramBlobs(context.Background(), []vfs.TelegramBlobRef{{ChannelID: cID, MessageID: mID}})
			}
			rollback()
			if cErr != nil {
				return "", cErr
			}
			return "", ctx.Err()
		}
		if bID == "" || cID == 0 || mID <= 0 {
			rollback()
			return "", errors.New("telegram did not confirm uploaded part")
		}
		partPlain := counter.n
		cumDone += partPlain
		uploaded = append(uploaded, uploadedPartInfo{
			nodeID: partNodeID, blobID: bID, chatID: cID, topicID: tID, msgID: mID,
			plainBytes: partPlain, partIdx: partIdx,
		})
		if partPlain < splitPartBytes {
			break
		}
	}

	if len(uploaded) == 0 {
		return "", errors.New("empty upload stream")
	}

	tx, err := req.db.BeginTx(ctx, nil)
	if err != nil {
		rollback()
		return "", err
	}
	defer func() { _ = tx.Rollback() }()

	fileName := req.fileName
	if uName, uErr := vfs.UniqueChildNameTx(ctx, tx, req.parentID, fileName, false); uErr == nil {
		fileName = uName
	}
	now := time.Now().Unix()
	for _, p := range uploaded {
		if _, err := tx.ExecContext(ctx, `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, blake3_hash, ref_count, dead_bytes, is_encrypted, created_at)
VALUES (?, ?, ?, ?, ?, ?, NULL, 1, 0, ?, ?)`,
			p.blobID, blobKind, p.chatID, p.topicID, p.msgID, p.plainBytes, isEnc, now); err != nil {
			rollback()
			return "", err
		}
	}
	p0 := uploaded[0]
	thumbSize := len(req.thumbWebP)
	if _, err := tx.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, zip_comp_size, part_index, part_group_id, thumb_size, is_trashed, created_at, updated_at)
VALUES (?, ?, ?, 'file', ?, ?, ?, ?, ?, 0, ?, ?, 0, ?, ?)`,
		primaryNodeID, req.parentID, fileName, req.mimeType, req.cat, cumDone, p0.blobID, p0.plainBytes, partGrpID, thumbSize, now, now); err != nil {
		rollback()
		return "", err
	}
	for _, p := range uploaded[1:] {
		if _, err := tx.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, part_index, part_group_id, is_trashed, created_at, updated_at)
VALUES (?, ?, ?, 'file_part', ?, ?, ?, ?, ?, ?, 0, ?, ?)`,
			p.nodeID, req.parentID, fileName, req.mimeType, req.cat, p.plainBytes, p.blobID, p.partIdx, partGrpID, now, now); err != nil {
			rollback()
			return "", err
		}
	}
	if err := tx.Commit(); err != nil {
		rollback()
		return "", err
	}

	if len(req.thumbWebP) > 0 {
		if s.thumbCache != nil {
			s.thumbCache.Put(req.drive, primaryNodeID, req.thumbWebP)
		}
		if s.thumbSync != nil {
			go s.thumbSync(s.baseCtx, req.drive, primaryNodeID, append([]byte(nil), req.thumbWebP...))
		}
	}
	if req.drive == "vault" {
		s.persistVaultIfUnlocked(ctx)
	}
	s.markDriveDirty(req.drive)
	s.hub.Broadcast("drive.refresh", map[string]any{"drive": req.drive})
	if req.jobID != "" {
		s.hub.Broadcast("transfer.progress", map[string]any{
			"job_id": req.jobID, "name": fileName, "drive": req.drive, "direction": "upload",
			"bytes_done": cumDone, "bytes_total": cumDone,
			"parts_done": len(uploaded), "parts_total": len(uploaded),
			"phase": "completed", "status": "completed",
		})
	}
	return primaryNodeID, nil
}

func (s *Server) uploadLargeLocalFile(batchCtx context.Context, p dirFileUploadParams) bool {
	f, openErr := os.Open(p.fp)
	if openErr != nil {
		p.reportFail(p.jobID, p.name, p.fi.Size(), openErr.Error())
		return false
	}
	fileCtx, fileCancel := context.WithCancel(batchCtx)
	s.registerDriveTransferCancel(p.jobID, p.drive, fileCancel)
	_, mpErr := s.uploadMultiPartStream(fileCtx, multiPartUploadReq{
		drive: p.drive, parentID: p.pID, fileName: p.name, mimeType: p.mime, cat: p.cat,
		jobID: p.jobID, totalSize: p.fi.Size(), db: p.db, src: f, vaultMK: p.vaultMK,
	})
	fileCancel()
	s.unregisterTransferCancel(p.jobID)
	_ = f.Close()
	if mpErr != nil {
		p.reportFail(p.jobID, p.name, p.fi.Size(), mpErr.Error())
		return false
	}
	return true
}
