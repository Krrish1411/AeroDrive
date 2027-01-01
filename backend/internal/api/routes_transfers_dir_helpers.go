package api

import (
	"context"
	"database/sql"
	"encoding/hex"
	"hash"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/zeebo/blake3"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/engine"
	"github.com/krrish1411/aerodrive/backend/internal/tg"
	"github.com/krrish1411/aerodrive/backend/internal/thumbs"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

type queuedUploadItem struct {
	fp    string
	name  string
	fi    os.FileInfo
	jobID string
	pID   string
}

func (s *Server) buildAndBroadcastQueuedItems(drive string, filePaths []string, resolveParent func(fp string) string) []queuedUploadItem {
	items := make([]queuedUploadItem, 0, len(filePaths))
	for _, fp := range filePaths {
		fi, err := os.Stat(fp)
		if err != nil || fi.IsDir() {
			continue
		}
		item := queuedUploadItem{
			fp:    fp,
			name:  filepath.Base(fp),
			fi:    fi,
			jobID: uuid.NewString(),
			pID:   resolveParent(fp),
		}
		items = append(items, item)
		s.hub.Broadcast("transfer.progress", map[string]any{
			"job_id": item.jobID, "name": item.name, "drive": drive,
			"direction": "upload", "bytes_done": 0, "bytes_total": fi.Size(),
			"parts_done": 0, "parts_total": 1, "phase": "queued", "status": "queued",
		})
	}
	return items
}

type dirFileUploadParams struct {
	drive      string
	db         *sql.DB
	fp         string
	fi         os.FileInfo
	pID        string
	name       string
	mime       string
	cat        string
	jobID      string
	vaultMK    []byte
	reportFail func(jobID, name string, size int64, reason string)
}

func (s *Server) uploadSingleDirFile(batchCtx context.Context, p dirFileUploadParams) (bool, bool) {
	drive, db, fp, fi := p.drive, p.db, p.fp, p.fi
	pID, name, mime, cat := p.pID, p.name, p.mime, p.cat
	jobID, vaultMK, reportFail := p.jobID, p.vaultMK, p.reportFail
	if uName, uErr := vfs.UniqueChildName(batchCtx, db, pID, name, false); uErr == nil {
		name = uName
	}
	if fi.Size() > splitPartBytes {
		return s.uploadLargeLocalFile(batchCtx, p), false
	}
	var preHash string
	if drive != "vault" {
		if hf, hErr := os.Open(fp); hErr == nil {
			hPre := blake3.New()
			_, cpErr := io.Copy(hPre, hf)
			_ = hf.Close()
			if cpErr == nil {
				preHash = hex.EncodeToString(hPre.Sum(nil))
				if newID, srcID, hit, dErr := engine.CheckAndLinkIndividualDedupWithSource(batchCtx, db, pID, name, mime, cat, preHash); dErr == nil && hit {
					if s.thumbCache != nil && srcID != "" {
						if cached, ok := s.thumbCache.Get(drive, srcID); ok && len(cached) > 0 {
							s.thumbCache.Put(drive, newID, cached)
						}
					}
					s.markDriveDirty(drive)
					s.hub.Broadcast("transfer.progress", map[string]any{
						"job_id": jobID, "name": name, "drive": drive,
						"direction": "upload", "bytes_done": fi.Size(), "bytes_total": fi.Size(),
						"parts_done": 1, "parts_total": 1, "phase": "deduped", "status": "deduped", "deduped": true,
					})
					return true, true
				}
			}
		}
	}
			logLabel := fp
			if drive == "vault" {
				logLabel = "<vault-item>"
			}
			if fi.Size() == 0 {
				if err := s.commitEmptyLocalFileNode(batchCtx, db, drive, pID, name, mime, cat, jobID); err != nil {
					reportFail(jobID, name, 0, err.Error())
					return false, false
				}
				return true, false
			}
			f, openErr := os.Open(fp)
			if openErr != nil {
				log.Printf("aerodrive: uploadLocalDir open %s: %v", logLabel, openErr)
				reportFail(jobID, name, fi.Size(), openErr.Error())
				return false, false
			}
			var readerSrc io.Reader = f
			var h hash.Hash
			if drive != "vault" && preHash == "" { h = blake3.New(); readerSrc = io.TeeReader(f, h) }
			fileCtx, fileCancel := context.WithTimeout(batchCtx, 60*time.Minute)
			s.registerDriveTransferCancel(jobID, drive, fileCancel)
			counter := &countingReader{r: readerSrc, waitPaused: s.pauseWaitFunc(fileCtx, jobID, name, drive, "upload", fi.Size()), onTick: func(done int64, speedBps int64) {
				var ms runtime.MemStats
				runtime.ReadMemStats(&ms)
				s.hub.Broadcast("transfer.progress", map[string]any{"job_id": jobID, "name": name, "drive": drive, "direction": "upload", "bytes_done": done, "bytes_total": fi.Size(), "speed_bps": speedBps, "ram_used_bytes": ms.HeapAlloc, "parts_done": 0, "parts_total": 1, "phase": "uploading", "status": "running"})
			}}
			var uploadSrc io.Reader = counter
			blobKind := "individual"
			isEnc := 0
			if drive == "vault" {
				blobKind = "vault_volume"
				isEnc = 1
				encReader, encErr := crypto.NewADVCEncryptReader(counter, vaultMK)
				if encErr != nil {
					fileCancel()
					s.unregisterTransferCancel(jobID)
					_ = f.Close()
					log.Printf("aerodrive: uploadLocalDir encrypt %s: %v", logLabel, encErr)
					reportFail(jobID, name, fi.Size(), encErr.Error())
					return false, false
				}
				uploadSrc = encReader
			}
			s.hub.Broadcast("transfer.progress", map[string]any{
				"job_id": jobID, "name": name, "drive": drive,
				"direction": "upload", "bytes_done": 0, "bytes_total": fi.Size(),
				"parts_done": 0, "parts_total": 1, "phase": "uploading", "status": "running",
			})
			nodeID := uuid.NewString()
			upCtx := tg.WithUploadMeta(fileCtx, name, mime)
			upCtx = attachNodeUploadCaption(upCtx, db, drive, vaultMK, tg.CaptionMeta{
				NodeID: nodeID, ParentID: pID, Name: name, NodeType: "file", MimeType: mime, Size: fi.Size(),
			})
			blobID, chatID, topicID, msgID, upErr := s.commitVol(upCtx, blobKind, uploadSrc)
			defer func() {
				fileCancel()
				s.unregisterTransferCancel(jobID)
			}()
			_ = f.Close()
			cancelled := s.abortIfCancelledWithOrphanCleanup(fileCtx, chatID, msgID)
			if upErr != nil || blobID == "" || cancelled {
				if !cancelled {
					s.cleanupOrphanTelegramMsg(chatID, msgID)
				}
				errMsg := "Upload failed"
				if upErr != nil { errMsg = upErr.Error() } else if cancelled { errMsg = "Upload cancelled" }
				log.Printf("aerodrive: uploadLocalDir upload %s: %v", logLabel, upErr)
				reportFail(jobID, name, fi.Size(), errMsg)
				return false, false
			}
			committed, reused := false, false
			defer func() {
				if !committed || reused {
					s.cleanupOrphanTelegramMsg(chatID, msgID)
				}
			}()
			var hashVal any
			if drive != "vault" && preHash != "" { hashVal = preHash } else if drive != "vault" && h != nil { hashVal = hex.EncodeToString(h.Sum(nil)) }
			ts := time.Now().Unix()
			tx, txErr := db.BeginTx(fileCtx, nil)
			if txErr != nil {
				log.Printf("aerodrive: uploadLocalDir begin tx %s: %v", logLabel, txErr)
				reportFail(jobID, name, fi.Size(), txErr.Error())
				return false, false
			}
			resolvedBlobID := blobID
			bRes, bErr := tx.ExecContext(fileCtx, `
INSERT OR IGNORE INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, blake3_hash, ref_count, dead_bytes, is_encrypted, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, 1, 0, ?, ?)`,
				blobID, blobKind, chatID, topicID, msgID, fi.Size(), hashVal, isEnc, ts)
			if bErr != nil {
				_ = tx.Rollback()
				log.Printf("aerodrive: uploadLocalDir insert blob %s: %v", logLabel, bErr)
				reportFail(jobID, name, fi.Size(), bErr.Error())
				return false, false
			}
			if rowsAff, _ := bRes.RowsAffected(); rowsAff == 0 && drive != "vault" && hashVal != nil {
				var existingID string
				if tx.QueryRowContext(fileCtx, `SELECT id FROM blobs WHERE kind = 'individual' AND blake3_hash = ? AND channel_id != 0 AND message_id > 0 AND size_bytes > 0 AND ref_count > 0 LIMIT 1`, hashVal).Scan(&existingID) == nil && existingID != "" {
					resolvedBlobID = existingID
					reused = true
					if _, rErr := tx.ExecContext(fileCtx, `UPDATE blobs SET ref_count = ref_count + 1 WHERE id = ?`, existingID); rErr != nil {
						_ = tx.Rollback()
						log.Printf("aerodrive: uploadLocalDir bump ref_count %s: %v", logLabel, rErr)
						reportFail(jobID, name, fi.Size(), rErr.Error())
						return false, false
					}
				}
			}
			if _, nErr := tx.ExecContext(fileCtx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at)
VALUES (?, ?, ?, 'file', ?, ?, ?, ?, 0, ?, ?)`,
				nodeID, pID, name, mime, cat, fi.Size(), resolvedBlobID, ts, ts); nErr != nil {
				_ = tx.Rollback()
				log.Printf("aerodrive: uploadLocalDir insert node %s: %v", logLabel, nErr)
				reportFail(jobID, name, fi.Size(), nErr.Error())
				return false, false
			}
			if cErr := tx.Commit(); cErr != nil {
				log.Printf("aerodrive: uploadLocalDir commit %s: %v", logLabel, cErr)
				reportFail(jobID, name, fi.Size(), cErr.Error())
				return false, false
			}
			committed = true
			if drive == "vault" {
				s.persistVaultIfUnlocked(batchCtx)
			}
			s.markDriveDirty(drive)
			if (cat == "photo" || strings.HasPrefix(mime, "image/")) && fi.Size() <= 15*1024*1024 {
				vEpoch := s.vaultEpoch.Load()
				if tf, tErr := os.Open(fp); tErr == nil {
					if thumb, gErr := thumbs.GenerateThumbnailRAM(tf); gErr == nil && len(thumb) > 0 {
						if s.thumbCache != nil && (drive != "vault" || (s.vaultHolder != nil && s.vaultHolder.IsUnlocked() && s.vaultEpoch.Load() == vEpoch)) {
							s.thumbCache.Put(drive, nodeID, thumb)
						}
						if drive != "vault" && s.thumbSync != nil {
							go s.thumbSync(s.baseCtx, drive, nodeID, thumb)
						}
					}
					_ = tf.Close()
				}
			} else if drive != "vault" && (cat == "video" || strings.HasPrefix(mime, "video/")) && fi.Size() <= 100*1024*1024 {
				go func(localPath, d, nid string) {
					if thumb, gErr := thumbs.ExtractVideoThumbFFmpeg(s.baseCtx, localPath); gErr == nil && len(thumb) > 0 {
						if s.thumbCache != nil { s.thumbCache.Put(d, nid, thumb) }
						s.markAsyncThumbReady(d, nid, len(thumb))
						if s.thumbSync != nil { s.thumbSync(s.baseCtx, d, nid, thumb) }
					}
				}(fp, drive, nodeID)
			} else if drive != "vault" && (mime == "application/pdf" || strings.HasSuffix(strings.ToLower(name), ".pdf")) && fi.Size() <= 25*1024*1024 {
				go func(localPath, d, nid string) {
					if thumb, gErr := thumbs.ExtractPdfThumbPdftoppm(s.baseCtx, localPath); gErr == nil && len(thumb) > 0 {
						if s.thumbCache != nil { s.thumbCache.Put(d, nid, thumb) }
						s.markAsyncThumbReady(d, nid, len(thumb))
						if s.thumbSync != nil { s.thumbSync(s.baseCtx, d, nid, thumb) }
					}
				}(fp, drive, nodeID)
			}
			s.hub.Broadcast("transfer.progress", map[string]any{
				"job_id": jobID, "name": name, "drive": drive,
				"direction": "upload", "bytes_done": fi.Size(), "bytes_total": fi.Size(),
				"parts_done": 1, "parts_total": 1, "phase": "completed", "status": "completed",
			})
	return true, false
}

func (s *Server) markAsyncThumbReady(drive, nodeID string, thumbLen int) {
	if thumbLen <= 0 {
		return
	}
	var db *sql.DB
	if drive == "vault" {
		if s.vaultDB != nil {
			db, _ = s.vaultDB.DB()
		}
	} else if s.normalDB != nil {
		db = s.normalDB.DB()
	}
	if db != nil {
		_, _ = db.ExecContext(
			s.baseCtx,
			`UPDATE nodes SET thumb_size = ?, updated_at = ? WHERE id = ? AND thumb_size = 0`,
			thumbLen, time.Now().Unix(), nodeID,
		)
	}
	if s.hub != nil {
		s.hub.Broadcast("drive.refresh", map[string]any{
			"drive":   drive,
			"node_id": nodeID,
			"reason":  "thumb_ready",
		})
	}
}
