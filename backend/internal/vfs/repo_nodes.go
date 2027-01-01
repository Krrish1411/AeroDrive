package vfs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Node represents a virtual file, folder, zip_folder, or zip_entry row.
type Node struct {
	ID             string  `json:"id"`
	ParentID       *string `json:"parent_id"`
	Name           string  `json:"name"`
	NodeType       string  `json:"node_type"`
	MimeType       string  `json:"mime_type"`
	Category       string  `json:"category"`
	SizeBytes      int64   `json:"size_bytes"`
	BlobID         *string `json:"blob_id,omitempty"`
	ZipOffset      int64   `json:"zip_offset"`
	ZipCompSize    int64   `json:"zip_comp_size"`
	ZipCompMethod  int64   `json:"zip_comp_method"`
	PartIndex      int64   `json:"part_index"`
	PartGroupID    *string `json:"part_group_id,omitempty"`
	ThumbAvailable bool    `json:"thumb_available"`
	Color          string  `json:"color,omitempty"`
	PlaybackPosSec int64   `json:"playback_pos_sec"`
	IsTrashed      bool    `json:"is_trashed"`
	TrashedAt      *int64  `json:"trashed_at,omitempty"`
	CreatedAt      int64   `json:"created_at"`
	UpdatedAt      int64   `json:"updated_at"`
	Path           string  `json:"path,omitempty"`
}

// ListOptions configures indexed pagination, filtering, and sorting for ListNodes.
type ListOptions struct {
	ParentID       string
	Category       string
	SearchQuery    string
	SortBy         string
	SortDir        string
	Limit          int
	Offset         int
	IncludeTrashed bool
	OnlyTrashed    bool
}

const nodeSelectCols = `
id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id,
zip_offset, zip_comp_size, zip_comp_method, part_index, part_group_id,
thumb_blob_id, thumb_size, COALESCE(color, ''), playback_pos_sec, is_trashed, trashed_at, created_at, updated_at`

// ListNodes returns a paginated slice of nodes and the total matching count.
func ListNodes(ctx context.Context, db *sql.DB, opts ListOptions) ([]Node, int, error) {
	limit := opts.Limit
	if limit <= 0 {
		limit = 200
	} else if limit > 2000 {
		limit = 2000
	}
	offset := opts.Offset
	if offset < 0 {
		offset = 0
	}

	conds := []string{"node_type != 'file_part'"}
	var args []any

	if opts.OnlyTrashed {
		conds = append(conds, "is_trashed = 1")
	} else if !opts.IncludeTrashed {
		conds = append(conds, "is_trashed = 0")
	}
	isGlobal := strings.TrimSpace(opts.SearchQuery) != "" || (opts.Category != "" && opts.Category != "all")
	if opts.ParentID != "" && !isGlobal { conds = append(conds, "parent_id = ?"); args = append(args, opts.ParentID) }
	if opts.Category != "" && opts.Category != "all" { conds = append(conds, "category = ? AND node_type NOT IN ('folder','zip_folder')"); args = append(args, opts.Category) }
	if q := strings.TrimSpace(opts.SearchQuery); q != "" {
		esc := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(strings.ToLower(q))
		conds = append(conds, "LOWER(name) LIKE ? ESCAPE '!'"); args = append(args, "%"+esc+"%")
	}
	where := ""
	if len(conds) > 0 { where = " WHERE " + strings.Join(conds, " AND ") }

	var total int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM nodes"+where, args...).Scan(&total); err != nil { return nil, 0, fmt.Errorf("vfs.listNodes: count: %w", err) }
	orderCol := safeSortColumn(opts.SortBy)
	orderDir := "ASC"
	if strings.EqualFold(opts.SortDir, "desc") { orderDir = "DESC" }
	query := "SELECT " + nodeSelectCols + " FROM nodes" + where + " ORDER BY (node_type IN ('folder','zip_folder')) DESC, " + orderCol + " " + orderDir + " LIMIT ? OFFSET ?"
	pageArgs := append(append([]any{}, args...), limit, offset)

	rows, err := db.QueryContext(ctx, query, pageArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("vfs.listNodes: query: %w", err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]Node, 0)
	for rows.Next() {
		n, err := scanNode(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("vfs.listNodes: scan: %w", err)
		}
		items = append(items, n)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("vfs.listNodes: rows: %w", err)
	}
	return items, total, nil
}

// GetNode fetches a single node by ID, returning ErrNodeNotFound if missing.
func GetNode(ctx context.Context, db *sql.DB, id string) (Node, error) {
	row := db.QueryRowContext(ctx, "SELECT "+nodeSelectCols+" FROM nodes WHERE id = ?", id)
	n, err := scanNode(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Node{}, fmt.Errorf("vfs.getNode: %w", ErrNodeNotFound)
		}
		return Node{}, fmt.Errorf("vfs.getNode: %w", err)
	}
	return n, nil
}

// CreateFolder inserts a new folder node under parentID atomically with auto-rename on collision.
func CreateFolder(ctx context.Context, db *sql.DB, id, parentID, name string) (Node, error) {
	clean, err := SanitizeNodeName(name)
	if err != nil { return Node{}, fmt.Errorf("vfs.createFolder: %w", err) }
	trimmed := truncateUTF8Name(clean, MaxFilenameBytes, true)
	if trimmed == "" { return Node{}, fmt.Errorf("vfs.createFolder: empty folder name") }
	tx, err := db.BeginTx(ctx, nil)
	if err != nil { return Node{}, fmt.Errorf("vfs.createFolder: begin tx: %w", err) }
	defer func() { _ = tx.Rollback() }()
	if parentID != "" {
		if u, uErr := UniqueChildNameTx(ctx, tx, parentID, trimmed, true); uErr == nil { trimmed = u }
	}
	now := time.Now().Unix()
	var p any
	if parentID != "" { p = parentID }
	const q = `INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, is_trashed, created_at, updated_at) VALUES (?, ?, ?, 'folder', 'inode/directory', 'other', 0, 0, ?, ?)`
	if _, err := tx.ExecContext(ctx, q, id, p, trimmed, now, now); err != nil {
		return Node{}, fmt.Errorf("vfs.createFolder: insert: %w", err)
	}
	n, err := scanNode(tx.QueryRowContext(ctx, "SELECT "+nodeSelectCols+" FROM nodes WHERE id = ?", id))
	if err != nil { return Node{}, err }
	if err := tx.Commit(); err != nil { return Node{}, fmt.Errorf("vfs.createFolder: commit: %w", err) }
	return n, nil
}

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
			if qErr := tx.QueryRowContext(ctx, `SELECT node_type, is_trashed FROM nodes WHERE id = ?`, tp).Scan(&tt, &tr); qErr != nil || tr != 0 || (tt != "folder" && tt != "zip_folder") {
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
		if u, uErr := UniqueChildNameTx(ctx, tx, targetStr, name, isFolder); uErr == nil {
			var selfID string
			if tx.QueryRowContext(ctx, `SELECT id FROM nodes WHERE parent_id = ? AND name = ? AND is_trashed = 0 LIMIT 1`, targetStr, name).Scan(&selfID) != nil || selfID != id {
				name = u
			}
		}
	}
	now := time.Now().Unix()
	if _, err := tx.ExecContext(ctx, `UPDATE nodes SET name = ?, parent_id = ?, updated_at = ? WHERE id = ?`, name, parent, now, id); err != nil {
		return Node{}, fmt.Errorf("vfs.renameOrMove: update: %w", err)
	}
	if newParentID != nil && current.PartGroupID != nil && *current.PartGroupID != "" && current.NodeType != "file_part" {
		_, _ = tx.ExecContext(ctx, `UPDATE nodes SET parent_id = ?, updated_at = ? WHERE part_group_id = ? AND node_type = 'file_part'`, parent, now, *current.PartGroupID)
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

type rowScanner interface {
	Scan(dest ...any) error
}

func scanNode(s rowScanner) (Node, error) {
	var (
		n         Node
		parentID  sql.NullString
		blobID    sql.NullString
		partGroup sql.NullString
		thumbBlob sql.NullString
		thumbSize int64
		isTrashed int64
		trashedAt sql.NullInt64
	)
	if err := s.Scan(
		&n.ID, &parentID, &n.Name, &n.NodeType, &n.MimeType, &n.Category, &n.SizeBytes, &blobID,
		&n.ZipOffset, &n.ZipCompSize, &n.ZipCompMethod, &n.PartIndex, &partGroup,
		&thumbBlob, &thumbSize, &n.Color, &n.PlaybackPosSec, &isTrashed, &trashedAt, &n.CreatedAt, &n.UpdatedAt,
	); err != nil {
		return Node{}, err
	}
	if parentID.Valid {
		v := parentID.String
		n.ParentID = &v
	}
	if blobID.Valid {
		v := blobID.String
		n.BlobID = &v
	}
	if partGroup.Valid {
		v := partGroup.String
		n.PartGroupID = &v
	}
	n.ThumbAvailable = (thumbBlob.Valid && thumbBlob.String != "") || thumbSize > 0
	n.IsTrashed = isTrashed != 0
	if trashedAt.Valid {
		v := trashedAt.Int64
		n.TrashedAt = &v
	}
	return n, nil
}

func safeSortColumn(sortBy string) string {
	switch strings.ToLower(strings.TrimSpace(sortBy)) {
	case "size", "size_bytes":
		return "size_bytes"
	case "updated_at":
		return "updated_at"
	case "created_at":
		return "created_at"
	default:
		return "name"
	}
}


// RepairOrphanAndCycleNodes repairs any nodes whose parent_id is missing or forms a cycle,
// reparenting them safely to the drive root at startup (Finding #9).
