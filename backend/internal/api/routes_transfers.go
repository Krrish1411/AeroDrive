package api

import (
	"context"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/engine"
	"github.com/krrish1411/aerodrive/backend/internal/tg"
	"github.com/krrish1411/aerodrive/backend/internal/thumbs"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
	"github.com/zeebo/blake3"
)

// handleStreamUpload processes multipart uploads STRICTLY via r.MultipartReader()
// (zero r.ParseMultipartForm, zero /tmp SSD spill).
const (
	maxFfmpegThumbSrcBytes = 100 * 1024 * 1024
)

func (s *Server) handleStreamUpload(w http.ResponseWriter, r *http.Request) {
	if s.IsOffline() {
		writeError(w, http.StatusServiceUnavailable, "OFFLINE_READ_ONLY", "Offline mode is enabled. Disable offline mode to upload files.")
		return
	}
	s.ramPurger.Touch()
	defer s.ramPurger.PurgeNow(false)
	q := r.URL.Query()
	drive := q.Get("drive")
	if drive == "" {
		drive = "normal"
	}
	parentID := q.Get("parent_id")
	if parentID == "" {
		if drive == "vault" {
			parentID = vfs.VaultRootID
		} else {
			parentID = vfs.NormalRootID
		}
	}

	var vaultMK []byte
	var startVaultEpoch uint64
	if drive == "vault" {
		if s.vaultKeyFn == nil {
			writeError(w, http.StatusLocked, "ERR_VAULT_LOCKED", "Vault is locked.")
			return
		}
		startVaultEpoch = s.VaultEpoch()
		mk, err := s.vaultKeyFn()
		if err != nil {
			writeError(w, http.StatusLocked, "ERR_VAULT_LOCKED", "Vault is locked.")
			return
		}
		vaultMK = mk
		defer clear(vaultMK)
	}

	db, ok := s.resolveDriveDB(w, drive)
	if !ok {
		return
	}

	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_MULTIPART", "Expected multipart/form-data stream.")
		return
	}

	jobID := q.Get("client_job_id")
	if jobID == "" {
		jobID = q.Get("job_id")
	}
	var (
		fileName  = q.Get("name")
		hintTotal, _ = strconv.ParseInt(q.Get("size_bytes"), 10, 64)
		thumbWebP []byte
		hashHex   string
		preNodeID string
		sizeBytes int64
		gotFile   bool
		blobID    string
		chatID    int64
		topicID   int64
		msgID     int64
	)

	if jobID == "" {
		jobID = uuid.NewString()
	}
	upCtxBase, upCancel := context.WithCancel(r.Context())
	s.registerDriveTransferCancel(jobID, drive, upCancel)
	defer func() {
		upCancel()
		s.unregisterTransferCancel(jobID)
	}()

	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			writeError(w, http.StatusBadRequest, "MULTIPART_READ_ERROR", err.Error())
			return
		}

		switch part.FormName() {
		case "thumb_webp":
			limited := io.LimitReader(part, thumbs.MaxClientThumbBytes+1)
			raw, rErr := io.ReadAll(limited)
			_ = part.Close()
			if rErr == nil && thumbs.ValidateClientWebP(raw) == nil {
				thumbWebP = raw
			}
		case "file":
			if fileName == "" {
				fileName = filepath.Base(part.FileName())
			}
			if cleanName, sErr := vfs.SanitizeNodeName(fileName); sErr == nil {
				fileName = cleanName
			} else {
				_ = part.Close()
				writeError(w, http.StatusBadRequest, "INVALID_FILENAME", sErr.Error())
				return
			}
			handled, nextPart := s.handleEmptyOrLargeStreamUpload(w, upCtxBase, db, drive, parentID, fileName, jobID, hintTotal, part, vaultMK, thumbWebP, startVaultEpoch)
			if handled {
				_ = part.Close()
				return
			}
			if s.commitVol != nil {
				var (
					tmpVidPath string
					tmpVidW    *cappedTempWriter
					srcReader  io.Reader = io.LimitReader(nextPart, splitPartBytes+1)
				)
				if drive == "normal" && inferCategory(fileName) == "video" && len(thumbWebP) == 0 && hintTotal > 0 && hintTotal <= maxFfmpegThumbSrcBytes {
					if tf, tfErr := os.CreateTemp("", "aerodrive-vthumb-*"+filepath.Ext(fileName)); tfErr == nil {
						tmpVidPath = tf.Name()
						_ = os.Chmod(tmpVidPath, 0o600)
						tmpVidW = &cappedTempWriter{f: tf, limit: maxFfmpegThumbSrcBytes}
						srcReader = io.TeeReader(io.LimitReader(nextPart, splitPartBytes+1), tmpVidW)
						defer func(w *cappedTempWriter, p string) { if w.f != nil { _ = w.f.Close(); w.f = nil }; _ = os.Remove(p) }(tmpVidW, tmpVidPath)
					}
				}
				hasher := blake3.New()
				emitID := jobID
				var lastVaultTouch time.Time
				counter := &countingReader{
					r:          io.TeeReader(srcReader, hasher),
					waitPaused: s.pauseWaitFunc(upCtxBase, emitID, fileName, drive, "upload", hintTotal),
					onTick: func(done int64, speedBps int64) {
						if drive == "vault" && s.vaultHolder != nil && time.Since(lastVaultTouch) >= 10*time.Second {
							lastVaultTouch = time.Now()
							s.vaultHolder.Touch()
						}
						if emitID == "" {
							return
						}
						var ms runtime.MemStats
						runtime.ReadMemStats(&ms)
						s.hub.Broadcast("transfer.progress", map[string]any{
							"job_id":         emitID,
							"name":           fileName,
							"drive":          drive,
							"direction":      "upload",
							"bytes_done":     done,
							"bytes_total":    hintTotal,
							"speed_bps":      speedBps,
							"ram_used_bytes": ms.HeapAlloc,
							"parts_done":     0,
							"parts_total":    1,
							"phase":          "uploading",
							"status":         "running",
						})
					},
				}
				var uploadSrc io.Reader = counter
				commitKind := "individual"
				if drive == "vault" {
					commitKind = "vault_volume"
					encReader, encErr := crypto.NewADVCEncryptReader(counter, vaultMK)
					if encErr != nil {
						_ = part.Close()
						writeError(w, http.StatusInternalServerError, "VAULT_ENCRYPT_FAILED", encErr.Error())
						return
					}
					uploadSrc = encReader
				}
				mimeForCap := inferMimeType(fileName)
				nodeID := uuid.NewString()
				uploadCtx := tg.WithUploadMeta(upCtxBase, fileName, mimeForCap)
				uploadCtx = attachNodeUploadCaption(uploadCtx, db, drive, vaultMK, tg.CaptionMeta{
					NodeID: nodeID, ParentID: parentID, Name: fileName, NodeType: "file", MimeType: mimeForCap, Size: hintTotal,
				})
				bID, cID, tID, mID, cErr := s.commitVol(uploadCtx, commitKind, uploadSrc)
				_ = part.Close()
				if counter.n > splitPartBytes {
					if cID != 0 && mID > 0 {
						s.deleteTelegramBlobs(context.Background(), []vfs.TelegramBlobRef{{ChannelID: cID, MessageID: mID}})
					}
					writeError(w, http.StatusRequestEntityTooLarge, "ERR_FILE_EXCEEDS_PART_LIMIT", "File exceeds 1.9 GB single-part limit; please retry with accurate size.")
					return
				}
				cancelled := s.abortIfCancelledWithOrphanCleanup(upCtxBase, cID, mID)
				if cErr != nil {
					if cID != 0 && mID > 0 && !cancelled {
						s.deleteTelegramBlobs(context.Background(), []vfs.TelegramBlobRef{{ChannelID: cID, MessageID: mID}})
					}
					writeError(w, http.StatusBadGateway, "TELEGRAM_UPLOAD_FAILED", cErr.Error())
					return
				}
				if cancelled {
					writeError(w, http.StatusConflict, "UPLOAD_CANCELLED", "Upload cancelled.")
					return
				}
				if hintTotal > 0 && counter.n == 0 {
					if cID != 0 && mID > 0 {
						s.deleteTelegramBlobs(context.Background(), []vfs.TelegramBlobRef{{ChannelID: cID, MessageID: mID}})
					}
					writeError(w, http.StatusBadRequest, "EMPTY_UPLOAD_STREAM", "Upload stream was empty; please retry.")
					return
				}
				if bID == "" || cID == 0 || mID <= 0 {
					writeError(w, http.StatusBadGateway, "TELEGRAM_UPLOAD_INCOMPLETE", "Telegram did not confirm uploaded message.")
					return
				}
				preNodeID = nodeID
				sum := hasher.Sum(nil)
				hashHex = hex.EncodeToString(sum)
				sizeBytes = counter.n
				blobID, chatID, topicID, msgID = bID, cID, tID, mID
				if tmpVidW != nil {
					if tmpVidW.f != nil {
						_ = tmpVidW.f.Close()
						tmpVidW.f = nil
					}
					if !tmpVidW.overflow && tmpVidW.written > 0 && len(thumbWebP) == 0 {
						if fb, fErr := thumbs.ExtractVideoThumbFFmpeg(r.Context(), tmpVidPath); fErr == nil && len(fb) > 0 {
							thumbWebP = fb
						}
					}
				}
			} else {
				hashHex, sizeBytes, err = engine.ComputeBLAKE3Stream(part)
				_ = part.Close()
				if err != nil {
					writeError(w, http.StatusInternalServerError, "UPLOAD_STREAM_FAILED", err.Error())
					return
				}
			}
			gotFile = true
		default:
			_ = part.Close()
		}
	}

	if !gotFile || fileName == "" {
		writeError(w, http.StatusBadRequest, "MISSING_FILE", "Multipart 'file' part is required.")
		return
	}
	if sizeBytes == 0 && s.commitVol == nil {
		if parsed, convErr := strconv.ParseInt(q.Get("size_bytes"), 10, 64); convErr == nil && parsed > 0 {
			sizeBytes = parsed
		}
	}

	cat := inferCategory(fileName)
	mimeType := inferMimeType(fileName)
	if blobID == "" {
		if nodeID, hit, dErr := engine.CheckAndLinkIndividualDedup(r.Context(), db, parentID, fileName, mimeType, cat, hashHex); dErr == nil && hit {
			if len(thumbWebP) > 0 && s.thumbCache != nil && (drive != "vault" || (s.vaultHolder != nil && s.vaultHolder.IsUnlocked() && s.VaultEpoch() == startVaultEpoch)) {
				s.thumbCache.Put(drive, nodeID, thumbWebP)
			}
			if drive == "vault" { clear(thumbWebP); s.persistVaultIfUnlocked(r.Context()) }
			writeJSON(w, http.StatusCreated, map[string]any{"node_id": nodeID, "deduped": true})
			return
		}
	}

	s.commitUploadedNode(w, r, uploadCommitParams{
		ctx: upCtxBase,
		drive: drive, db: db, parentID: parentID, fileName: fileName,
		mimeType: mimeType, cat: cat, jobID: jobID, nodeID: preNodeID, blobID: blobID,
		chatID: chatID, topicID: topicID, msgID: msgID, hashHex: hashHex,
		sizeBytes: sizeBytes, thumbWebP: thumbWebP, startVaultEpoch: startVaultEpoch,
	})
}
