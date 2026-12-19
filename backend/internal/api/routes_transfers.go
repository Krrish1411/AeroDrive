package api

import (
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/krrish1411/aerodrive/backend/internal/engine"
	"github.com/krrish1411/aerodrive/backend/internal/thumbs"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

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
		clear(mk)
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
			hashHex, sizeBytes, err = engine.ComputeBLAKE3Stream(part)
			_ = part.Close()
			if err != nil {
				writeError(w, http.StatusInternalServerError, "UPLOAD_STREAM_FAILED", err.Error())
				return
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
	if nodeID, hit, dErr := engine.CheckAndLinkIndividualDedup(r.Context(), db, parentID, fileName, "", cat, hashHex); dErr == nil && hit {
		if len(thumbWebP) > 0 && s.thumbCache != nil {
			s.thumbCache.Put(drive, nodeID, thumbWebP)
		}
		if drive == "vault" {
			s.persistVaultIfUnlocked(r.Context())
		}
		writeJSON(w, http.StatusCreated, map[string]any{"node_id": nodeID, "deduped": true})
		return
	}

	nodeID := uuid.NewString()
	now := time.Now().Unix()
	if _, err := db.ExecContext(r.Context(), `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, is_trashed, created_at, updated_at)
VALUES (?, ?, ?, 'file', 'application/octet-stream', ?, ?, 0, ?, ?)`,
		nodeID, parentID, fileName, cat, sizeBytes, now, now); err != nil {
		writeError(w, http.StatusInternalServerError, "NODE_INSERT_FAILED", err.Error())
		return
	}
	if len(thumbWebP) > 0 && s.thumbCache != nil {
		s.thumbCache.Put(drive, nodeID, thumbWebP)
	}
	if drive == "vault" {
		s.persistVaultIfUnlocked(r.Context())
	}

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
