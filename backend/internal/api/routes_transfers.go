package api

import (
	"database/sql"
	"encoding/hex"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/engine"
	"github.com/krrish1411/aerodrive/backend/internal/thumbs"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
	"github.com/zeebo/blake3"
)

type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

// handleStreamUpload processes multipart uploads STRICTLY via r.MultipartReader()
// (zero r.ParseMultipartForm, zero /tmp SSD spill).
func (s *Server) handleStreamUpload(w http.ResponseWriter, r *http.Request) {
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

	var (
		fileName  = q.Get("name")
		thumbWebP []byte
		hashHex   string
		sizeBytes int64
		gotFile   bool
		blobID    string
		chatID    int64
		topicID   int64
		msgID     int64
	)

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
				counter := &countingReader{r: io.TeeReader(part, hasher)}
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
				bID, cID, tID, mID, cErr := s.commitVol(r.Context(), commitKind, uploadSrc)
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

	var nullableBlob sql.NullString
	if blobID != "" {
		blobKind := "individual"
		isEnc := 0
		var hashVal any = hashHex
		if drive == "vault" {
			blobKind = "vault_volume"
			isEnc = 1
			hashVal = nil
		}
		if _, bErr := db.ExecContext(r.Context(), `
INSERT OR IGNORE INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, blake3_hash, ref_count, dead_bytes, is_encrypted, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, 1, 0, ?, ?)`,
			blobID, blobKind, chatID, topicID, msgID, sizeBytes, hashVal, isEnc, now); bErr != nil {
			writeError(w, http.StatusInternalServerError, "BLOB_INSERT_FAILED", bErr.Error())
			return
		}
		nullableBlob = sql.NullString{String: blobID, Valid: true}
	}

	if _, err := db.ExecContext(r.Context(), `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, is_trashed, created_at, updated_at)
VALUES (?, ?, ?, 'file', ?, ?, ?, ?, 0, ?, ?)`,
		nodeID, parentID, fileName, mimeType, cat, sizeBytes, nullableBlob, now, now); err != nil {
		writeError(w, http.StatusInternalServerError, "NODE_INSERT_FAILED", err.Error())
		return
	}
	if len(thumbWebP) > 0 && s.thumbCache != nil {
		s.thumbCache.Put(drive, nodeID, thumbWebP)
	}
	if drive == "vault" {
		s.persistVaultIfUnlocked(r.Context())
	}
	s.markDriveDirty(drive)

	s.hub.Broadcast("transfer.progress", map[string]any{
		"job_id":      nodeID,
		"name":        fileName,
		"drive":       drive,
		"direction":   "upload",
		"bytes_done":  sizeBytes,
		"bytes_total": sizeBytes,
		"speed_bps":   0,
		"status":      "completed",
	})
	writeJSON(w, http.StatusCreated, map[string]any{"node_id": nodeID, "deduped": false})
}

func inferMimeType(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	case ".mp4":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	case ".mkv":
		return "video/x-matroska"
	case ".mov":
		return "video/quicktime"
	case ".mp3":
		return "audio/mpeg"
	case ".wav":
		return "audio/wav"
	case ".ogg":
		return "audio/ogg"
	case ".flac":
		return "audio/flac"
	case ".pdf":
		return "application/pdf"
	case ".txt", ".md", ".csv":
		return "text/plain; charset=utf-8"
	case ".zip":
		return "application/zip"
	}
	if detected := mime.TypeByExtension(ext); detected != "" {
		return detected
	}
	return "application/octet-stream"
}

func inferCategory(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".jpg", ".jpeg", ".png", ".webp", ".gif", ".heic":
		return "photo"
	case ".mp4", ".mkv", ".mov", ".webm", ".avi":
		return "video"
	case ".pdf", ".doc", ".docx", ".txt", ".md", ".csv":
		return "doc"
	case ".zip", ".7z", ".rar", ".tar", ".gz":
		return "archive"
	case ".mp3", ".flac", ".aac", ".wav", ".ogg":
		return "audio"
	default:
		return "other"
	}
}
