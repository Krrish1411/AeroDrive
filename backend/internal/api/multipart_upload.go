package api

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/tg"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
	"github.com/zeebo/blake3"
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
	vaultMK         []byte
	thumbWebP       []byte
	startVaultEpoch uint64
}

type uploadedPartInfo struct {
	nodeID     string
	blobID     string
	chatID     int64
	topicID    int64
	msgID      int64
	plainBytes int64
	partIdx    int
	hashHex    string
}

func (s *Server) uploadMultiPartStream(ctx context.Context, req multiPartUploadReq) (string, error) {
	if s.commitVol == nil {
		return "", errors.New("storage channel not configured")
	}
	partsTotal := 0
	if req.totalSize > 0 {
		partsTotal = int((req.totalSize + splitPartBytes - 1) / splitPartBytes)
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
				payload := map[string]any{
					"job_id": req.jobID, "name": req.fileName, "drive": req.drive,
					"direction": "upload", "bytes_done": cumDone + partDone, "bytes_total": req.totalSize,
					"speed_bps": speedBps, "ram_used_bytes": ms.HeapAlloc,
					"parts_done": partIdx, "phase": "uploading", "status": "running",
				}
				if partsTotal > 0 {
					payload["parts_total"] = partsTotal
				}
				s.hub.Broadcast("transfer.progress", payload)
			},
		}

		var partSrc io.Reader = counter
		var partH hash.Hash
		if req.drive == "vault" {
			encReader, encErr := crypto.NewADVCEncryptReader(counter, req.vaultMK)
			if encErr != nil {
				rollback()
				return "", encErr
			}
			partSrc = encReader
		} else {
			partH = blake3.New()
			partSrc = io.TeeReader(counter, partH)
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
			if cErr != nil && cID != 0 && mID > 0 {
				s.deleteTelegramBlobs(context.Background(), []vfs.TelegramBlobRef{{ChannelID: cID, MessageID: mID}})
				cID, mID = 0, 0
			}
			// Never retry a non-seekable stream after any bytes were read or Vault ADVC started encrypting.
			if cErr == nil || ctx.Err() != nil || counter.n > 0 || req.drive == "vault" || attempt == 2 {
				break
			}
			t := time.NewTimer(time.Duration(attempt+1) * 2 * time.Second)
			select {
			case <-ctx.Done():
				t.Stop()
				cErr = ctx.Err()
			case <-t.C:
			}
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
		partHash := ""
		if partH != nil && partIdx == 0 && req.totalSize > 0 && partPlain == req.totalSize {
			partHash = hex.EncodeToString(partH.Sum(nil))
		}
		uploaded = append(uploaded, uploadedPartInfo{
			nodeID: partNodeID, blobID: bID, chatID: cID, topicID: tID, msgID: mID,
			plainBytes: partPlain, partIdx: partIdx, hashHex: partHash,
		})
		if partPlain < splitPartBytes {
			break
		}
	}

	if len(uploaded) == 0 {
		return "", errors.New("empty upload stream")
	}

	return s.commitMultiPartUpload(ctx, req, primaryNodeID, partGrpID, blobKind, isEnc, cumDone, uploaded, rollback)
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
		startVaultEpoch: p.startVaultEpoch,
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
