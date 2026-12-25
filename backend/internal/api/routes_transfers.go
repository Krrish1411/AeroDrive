package api

import (
	"context"
	"database/sql"
	"encoding/hex"
	"io"
	"net/http"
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
const maxSingleUploadBytes = 1900 * 1024 * 1024 // 1.9 GB cap until multi-part splitting is implemented (Finding #25)

func (s *Server) handleStreamUpload(w http.ResponseWriter, r *http.Request) {
	if s.IsOffline() {
		writeError(w, http.StatusServiceUnavailable, "OFFLINE_READ_ONLY", "Offline mode is enabled. Disable offline mode to upload files.")
		return
	}
	if r.ContentLength > maxSingleUploadBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "ERR_FILE_TOO_LARGE", "Files larger than 1.9 GB are not yet supported (multi-part splitting coming in a future release).")
		return
	}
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
	if drive == "vault" {
		if s.vaultKeyFn == nil {
			writeError(w, http.StatusLocked, "ERR_VAULT_LOCKED", "Vault is locked.")
			return
		}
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
		sizeBytes int64
		gotFile   bool
		blobID    string
		chatID    int64
		topicID   int64
		msgID     int64
	)

	if hintTotal > maxSingleUploadBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "ERR_FILE_TOO_LARGE", "Files larger than 1.9 GB are not yet supported (multi-part splitting coming in a future release).")
		return
	}
	if jobID == "" {
		jobID = uuid.NewString()
	}
	upCtxBase, upCancel := context.WithCancel(r.Context())
	s.registerTransferCancel(jobID, upCancel)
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
			if s.commitVol != nil {
				hasher := blake3.New()
				emitID := jobID
				counter := &countingReader{
					r: io.TeeReader(part, hasher),
					onTick: func(done int64, speedBps int64) {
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
				uploadCtx := tg.WithUploadMeta(upCtxBase, fileName, inferMimeType(fileName))
				bID, cID, tID, mID, cErr := s.commitVol(uploadCtx, commitKind, uploadSrc)
				_ = part.Close()
				if cErr != nil {
					writeError(w, http.StatusBadGateway, "TELEGRAM_UPLOAD_FAILED", cErr.Error())
					return
				}
				sum := hasher.Sum(nil)
				hashHex = hex.EncodeToString(sum)
				sizeBytes = counter.n
				blobID, chatID, topicID, msgID = bID, cID, tID, mID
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
	if sizeBytes == 0 {
		if parsed, convErr := strconv.ParseInt(q.Get("size_bytes"), 10, 64); convErr == nil && parsed > 0 {
			sizeBytes = parsed
		}
	}

	cat := inferCategory(fileName)
	mimeType := inferMimeType(fileName)
	if blobID == "" {
		if nodeID, hit, dErr := engine.CheckAndLinkIndividualDedup(r.Context(), db, parentID, fileName, mimeType, cat, hashHex); dErr == nil && hit {
			if len(thumbWebP) > 0 && s.thumbCache != nil {
				s.thumbCache.Put(drive, nodeID, thumbWebP)
			}
			if drive == "vault" {
				s.persistVaultIfUnlocked(r.Context())
			}
			writeJSON(w, http.StatusCreated, map[string]any{"node_id": nodeID, "deduped": true})
			return
		}
	}

	nodeID := uuid.NewString()
	now := time.Now().Unix()

	tx, err := db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_TX_FAILED", err.Error())
		return
	}
	defer func() { _ = tx.Rollback() }()

	var nullableBlob sql.NullString
	deduped := false
	if blobID != "" {
		blobKind := "individual"
		isEnc := 0
		var hashVal any = hashHex
		if drive == "vault" {
			blobKind = "vault_volume"
			isEnc = 1
			hashVal = nil
		}

		reused := false
		dupMsgID := msgID
		dupChatID := chatID
		if blobKind == "individual" && hashHex != "" {
			var existingID string
			if qErr := tx.QueryRowContext(r.Context(),
				`SELECT id FROM blobs WHERE kind = 'individual' AND blake3_hash = ? LIMIT 1`, hashHex).Scan(&existingID); qErr == nil && existingID != "" {
				if _, uErr := tx.ExecContext(r.Context(), `UPDATE blobs SET ref_count = ref_count + 1 WHERE id = ?`, existingID); uErr != nil {
					writeError(w, http.StatusInternalServerError, "BLOB_REF_UPDATE_FAILED", uErr.Error())
					return
				}
				blobID = existingID
				reused = true
				deduped = true
			}
		}

		if !reused {
			if _, bErr := tx.ExecContext(r.Context(), `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, blake3_hash, ref_count, dead_bytes, is_encrypted, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, 1, 0, ?, ?)`,
				blobID, blobKind, chatID, topicID, msgID, sizeBytes, hashVal, isEnc, now); bErr != nil {
				writeError(w, http.StatusInternalServerError, "BLOB_INSERT_FAILED", bErr.Error())
				return
			}
		}
		nullableBlob = sql.NullString{String: blobID, Valid: true}
		if reused && dupChatID != 0 && dupMsgID > 0 {
			defer func(ch int64, mid int64) {
				s.deleteTelegramBlobs(context.Background(), []vfs.TelegramBlobRef{{ChannelID: ch, MessageID: mid}})
			}(dupChatID, dupMsgID)
		}
	}

	thumbSize := len(thumbWebP)
	if _, err := tx.ExecContext(r.Context(), `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, thumb_size, is_trashed, created_at, updated_at)
VALUES (?, ?, ?, 'file', ?, ?, ?, ?, ?, 0, ?, ?)`,
		nodeID, parentID, fileName, mimeType, cat, sizeBytes, nullableBlob, thumbSize, now, now); err != nil {
		writeError(w, http.StatusInternalServerError, "NODE_INSERT_FAILED", err.Error())
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "DB_COMMIT_FAILED", err.Error())
		return
	}
	if len(thumbWebP) > 0 {
		if s.thumbCache != nil {
			s.thumbCache.Put(drive, nodeID, thumbWebP)
		}
		if drive != "vault" && s.thumbSync != nil {
			cp := append([]byte(nil), thumbWebP...)
			go s.thumbSync(s.baseCtx, drive, nodeID, cp)
		}
	}
	if drive == "vault" {
		s.persistVaultIfUnlocked(r.Context())
	}
	s.markDriveDirty(drive)

	if jobID == "" {
		jobID = nodeID
	}
	s.hub.Broadcast("transfer.progress", map[string]any{
		"job_id":      jobID,
		"name":        fileName,
		"drive":       drive,
		"direction":   "upload",
		"bytes_done":  sizeBytes,
		"bytes_total": sizeBytes,
		"parts_done":  1,
		"parts_total": 1,
		"phase":       "completed",
		"status":      "completed",
	})
	writeJSON(w, http.StatusCreated, map[string]any{"node_id": nodeID, "deduped": deduped})
}
