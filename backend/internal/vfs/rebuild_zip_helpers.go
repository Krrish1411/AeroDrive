package vfs

import (
	"context"
	"database/sql"
	"fmt"
	"path"
	"strings"

	"github.com/google/uuid"
)

func inferRebuildCategory(name, mime string) string {
	lm := strings.ToLower(mime)
	switch {
	case strings.HasPrefix(lm, "image/"):
		return "photo"
	case strings.HasPrefix(lm, "video/"):
		return "video"
	case strings.HasPrefix(lm, "audio/"):
		return "audio"
	case lm == "application/pdf" || strings.HasPrefix(lm, "text/"):
		return "doc"
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".jpg", ".jpeg", ".png", ".webp", ".gif", ".heic":
		return "photo"
	case ".mp4", ".mkv", ".webm", ".mov", ".avi":
		return "video"
	case ".mp3", ".flac", ".wav", ".m4a", ".ogg":
		return "audio"
	case ".pdf", ".doc", ".docx", ".txt", ".md", ".csv", ".xlsx":
		return "doc"
	case ".zip", ".tar", ".gz", ".7z", ".rar":
		return "archive"
	default:
		return "other"
	}
}

func isContiguousParts(parts []RebuiltMessage, expected int) bool {
	if len(parts) != expected || expected <= 1 {
		return false
	}
	base := parts[0].PartIdx
	if base != 0 && base != 1 {
		return false
	}
	for idx, p := range parts {
		if p.PartIdx != base+idx {
			return false
		}
	}
	return true
}

func applyZipManifestEntries(
	ctx context.Context,
	tx *sql.Tx,
	zipFolderID, blobID string,
	m ZipManifest,
	existingNodes map[string]bool,
	ts int64,
) (int, error) {
	dirCache := map[string]string{"": zipFolderID}
	added := 0
	ensureDir := func(relDir string) (string, error) {
		relDir = strings.Trim(strings.ReplaceAll(relDir, "\\", "/"), "/")
		if id, ok := dirCache[relDir]; ok {
			return id, nil
		}
		cur := zipFolderID
		acc := ""
		for _, seg := range strings.Split(relDir, "/") {
			if seg == "" || seg == "." || seg == ".." {
				continue
			}
			if acc == "" {
				acc = seg
			} else {
				acc = acc + "/" + seg
			}
			if id, ok := dirCache[acc]; ok {
				cur = id
				continue
			}
			dirID := shortFolderHashID(zipFolderID, acc)
			if _, err := tx.ExecContext(ctx, `
INSERT OR IGNORE INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, is_trashed, created_at, updated_at)
VALUES (?, ?, ?, 'folder', 'inode/directory', 'other', 0, 0, ?, ?)`,
				dirID, cur, seg, ts, ts); err != nil {
				return "", fmt.Errorf("vfs.applyTelegramRebuild: zip subfolder %s: %w", acc, err)
			}
			if !existingNodes[dirID] {
				existingNodes[dirID] = true
				added++
			}
			dirCache[acc] = dirID
			cur = dirID
		}
		return cur, nil
	}

	for _, e := range m.Entries {
		clean := strings.Trim(strings.ReplaceAll(e.RelPath, "\\", "/"), "/")
		if clean == "" {
			continue
		}
		parentID := zipFolderID
		if dir := path.Dir(clean); dir != "." && dir != "" {
			var err error
			parentID, err = ensureDir(dir)
			if err != nil {
				return added, err
			}
		}
		base := path.Base(clean)
		entryID := strings.TrimSpace(e.NodeID)
		if entryID == "" {
			entryID = uuid.NewString()
		}
		mime := strings.TrimSpace(e.MimeType)
		if mime == "" {
			mime = "application/octet-stream"
		}
		if _, err := tx.ExecContext(ctx, `
INSERT OR REPLACE INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, zip_offset, zip_comp_size, zip_comp_method, is_trashed, created_at, updated_at)
VALUES (?, ?, ?, 'zip_entry', ?, ?, ?, ?, ?, ?, ?, 0, ?, ?)`,
			entryID, parentID, base, mime, inferRebuildCategory(base, mime), e.Size, blobID, e.Offset, e.CompSize, e.Method, ts, ts); err != nil {
			return added, fmt.Errorf("vfs.applyTelegramRebuild: zip entry %s: %w", base, err)
		}
		if !existingNodes[entryID] {
			existingNodes[entryID] = true
			added++
		}
	}
	for _, ed := range m.EmptyDirs {
		if _, err := ensureDir(ed); err != nil {
			return added, err
		}
	}
	return added, nil
}
