package vfs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// RenameOrMoveNode updates a node's name and/or parent_id atomically.
func RenameOrMoveNode(ctx context.Context, db *sql.DB, id string, newName, newParentID *string) (Node, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return Node{}, fmt.Errorf("vfs.renameOrMove: begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	current, err := scanNode(tx.QueryRowContext(ctx, "SELECT "+nodeSelectCols+" FROM nodes WHERE id = ?", id))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Node{}, fmt.Errorf("vfs.getNode: %w", ErrNodeNotFound)
		}
		return Node{}, err
	}
	name, isFolder := current.Name, current.NodeType == "folder" || current.NodeType == "zip_folder"
	if newName != nil {
		clean, sErr := SanitizeNodeName(*newName)
		if sErr != nil {
			return Node{}, fmt.Errorf("vfs.renameOrMove: %w", sErr)
		}
		if name = truncateUTF8Name(clean, MaxFilenameBytes, isFolder); name == "" {
			return Node{}, fmt.Errorf("vfs.renameOrMove: empty name")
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
				return Node{}, fmt.Errorf("ERR_INVALID_MOVE: cannot move folder into itself")
			}
			var tt string
			var tr int
			if qErr := tx.QueryRowContext(ctx, `SELECT node_type, is_trashed FROM nodes WHERE id = ?`, tp).Scan(&tt, &tr); qErr != nil || tr != 0 || tt != "folder" {
				return Node{}, fmt.Errorf("ERR_INVALID_MOVE: target folder is unavailable")
			}
			for cur, seen := tp, map[string]bool{id: true}; cur != ""; {
				if seen[cur] {
					return Node{}, fmt.Errorf("ERR_INVALID_MOVE: cannot move folder into its own subfolder")
				}
				seen[cur] = true
				var next sql.NullString
				if tx.QueryRowContext(ctx, `SELECT parent_id FROM nodes WHERE id = ?`, cur).Scan(&next) != nil || !next.Valid {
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
			return Node{}, fmt.Errorf("vfs.renameOrMove: unique name: %w", uErr)
		}
		name = u
	}
	now := time.Now().Unix()
	if _, err := tx.ExecContext(ctx, `UPDATE nodes SET name = ?, parent_id = ?, updated_at = MAX(COALESCE(updated_at, 0) + 1, ?) WHERE id = ?`, name, parent, now, id); err != nil {
		return Node{}, fmt.Errorf("vfs.renameOrMove: update: %w", err)
	}
	if newParentID != nil && current.PartGroupID != nil && *current.PartGroupID != "" && current.NodeType != "file_part" {
		if _, err := tx.ExecContext(ctx, `UPDATE nodes SET parent_id = ?, updated_at = MAX(COALESCE(updated_at, 0) + 1, ?) WHERE part_group_id = ? AND node_type = 'file_part'`, parent, now, *current.PartGroupID); err != nil {
			return Node{}, fmt.Errorf("vfs.renameOrMove: move file_part siblings: %w", err)
		}
	}
	updated, err := scanNode(tx.QueryRowContext(ctx, "SELECT "+nodeSelectCols+" FROM nodes WHERE id = ?", id))
	if err != nil {
		return Node{}, err
	}
	if err := tx.Commit(); err != nil {
		return Node{}, fmt.Errorf("vfs.renameOrMove: commit: %w", err)
	}
	return updated, nil
}
