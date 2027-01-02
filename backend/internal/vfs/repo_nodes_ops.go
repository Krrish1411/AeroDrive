package vfs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"mime"
	"path/filepath"
	"strings"
	"time"
)

// ErrNodeTrashed indicates a rename/move attempted on an item currently in Trash.
var ErrNodeTrashed = errors.New("ERR_NODE_TRASHED")

func inferNodeMimeAndCategory(name string) (string, string) {
	ext := strings.ToLower(filepath.Ext(name))
	mimeType := "application/octet-stream"
	switch ext {
	case ".mp4":
		mimeType = "video/mp4"
	case ".mkv":
		mimeType = "video/x-matroska"
	case ".webm":
		mimeType = "video/webm"
	case ".mov":
		mimeType = "video/quicktime"
	case ".mp3":
		mimeType = "audio/mpeg"
	case ".wav":
		mimeType = "audio/wav"
	case ".ogg":
		mimeType = "audio/ogg"
	case ".flac":
		mimeType = "audio/flac"
	case ".pdf":
		mimeType = "application/pdf"
	case ".txt", ".md", ".csv":
		mimeType = "text/plain; charset=utf-8"
	case ".zip":
		mimeType = "application/zip"
	default:
		if detected := mime.TypeByExtension(ext); detected != "" {
			mimeType = detected
		}
	}
	cat := "other"
	switch ext {
	case ".jpg", ".jpeg", ".png", ".webp", ".gif", ".heic":
		cat = "photo"
	case ".mp4", ".mkv", ".mov", ".webm", ".avi":
		cat = "video"
	case ".pdf", ".doc", ".docx", ".txt", ".md", ".csv":
		cat = "doc"
	case ".zip", ".7z", ".rar", ".tar", ".gz":
		cat = "archive"
	case ".mp3", ".flac", ".aac", ".wav", ".ogg":
		cat = "audio"
	}
	return mimeType, cat
}

// RenameOrMoveNode updates a node's name, parent_id, and optional color atomically.
func RenameOrMoveNode(ctx context.Context, db *sql.DB, id string, newName, newParentID *string, colorOpt ...*string) (Node, error) {
	var colorPtr *string
	if len(colorOpt) > 0 {
		colorPtr = colorOpt[0]
	}
	var updated Node
	err := WithImmediateWriteTx(ctx, db, func(tx *sql.Tx) error {
		current, err := scanNode(tx.QueryRowContext(ctx, "SELECT "+nodeSelectCols+" FROM nodes WHERE id = ?", id))
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("vfs.getNode: %w", ErrNodeNotFound)
			}
			return err
		}
		if current.IsTrashed {
			return fmt.Errorf("%w: restore item from Trash before renaming or moving", ErrNodeTrashed)
		}
		name, isFolder := current.Name, current.NodeType == "folder" || current.NodeType == "zip_folder"
		mimeType, category := current.MimeType, current.Category
		if newName != nil {
			clean, sErr := SanitizeNodeName(*newName)
			if sErr != nil {
				return fmt.Errorf("vfs.renameOrMove: %w", sErr)
			}
			if name = truncateUTF8Name(clean, MaxFilenameBytes, isFolder); name == "" {
				return fmt.Errorf("vfs.renameOrMove: empty name")
			}
			if !isFolder && !strings.EqualFold(filepath.Ext(current.Name), filepath.Ext(name)) {
				mimeType, category = inferNodeMimeAndCategory(name)
			}
		}
		var parent any
		if current.ParentID != nil {
			parent = *current.ParentID
		}
		if newParentID != nil {
			if *newParentID == "" {
				parent = nil
			} else {
				tp := *newParentID
				if tp == id {
					return fmt.Errorf("ERR_INVALID_MOVE: cannot move folder into itself")
				}
				var tt string
				var tr int
				if qErr := tx.QueryRowContext(ctx, `SELECT node_type, is_trashed FROM nodes WHERE id = ?`, tp).Scan(&tt, &tr); qErr != nil || tr != 0 || tt != "folder" {
					return fmt.Errorf("ERR_INVALID_MOVE: target folder is unavailable")
				}
				for cur, seen := tp, map[string]bool{id: true}; cur != ""; {
					if seen[cur] {
						return fmt.Errorf("ERR_INVALID_MOVE: cannot move folder into its own subfolder")
					}
					seen[cur] = true
					var next sql.NullString
					qErr := tx.QueryRowContext(ctx, `SELECT parent_id FROM nodes WHERE id = ?`, cur).Scan(&next)
					if qErr != nil {
						if errors.Is(qErr, sql.ErrNoRows) {
							break
						}
						return fmt.Errorf("vfs.renameOrMove: ancestor scan: %w", qErr)
					}
					if !next.Valid {
						break
					}
					cur = next.String
				}
				parent = tp
			}
		}
		if targetStr, ok := parent.(string); ok && targetStr != "" && (newName != nil || newParentID != nil) {
			u, uErr := UniqueChildNameExcludingTx(ctx, tx, targetStr, name, isFolder, id)
			if uErr != nil {
				return fmt.Errorf("vfs.renameOrMove: unique name: %w", uErr)
			}
			name = u
		}
		now := time.Now().Unix()
		colorVal := current.Color
		if colorPtr != nil {
			colorVal = *colorPtr
		}
		if _, err := tx.ExecContext(ctx, `UPDATE nodes SET name = ?, parent_id = ?, mime_type = ?, category = ?, color = ?, updated_at = MAX(COALESCE(updated_at, 0) + 1, ?) WHERE id = ?`, name, parent, mimeType, category, colorVal, now, id); err != nil {
			return fmt.Errorf("vfs.renameOrMove: update: %w", err)
		}
		if newParentID != nil && current.PartGroupID != nil && *current.PartGroupID != "" && current.NodeType != "file_part" {
			if _, err := tx.ExecContext(ctx, `UPDATE nodes SET parent_id = ?, updated_at = MAX(COALESCE(updated_at, 0) + 1, ?) WHERE part_group_id = ? AND node_type = 'file_part'`, parent, now, *current.PartGroupID); err != nil {
				return fmt.Errorf("vfs.renameOrMove: move file_part siblings: %w", err)
			}
		}
		n, err := scanNode(tx.QueryRowContext(ctx, "SELECT "+nodeSelectCols+" FROM nodes WHERE id = ?", id))
		if err != nil {
			return err
		}
		updated = n
		return nil
	})
	if err != nil {
		return Node{}, fmt.Errorf("vfs.renameOrMove: %w", err)
	}
	return updated, nil
}
