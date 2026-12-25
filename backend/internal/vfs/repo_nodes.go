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
	} else if limit > 500 {
		limit = 500
	}
	offset := opts.Offset
	if offset < 0 {
		offset = 0
	}

	var conds []string
	var args []any

	if opts.OnlyTrashed {
		conds = append(conds, "is_trashed = 1")
	} else if !opts.IncludeTrashed {
		conds = append(conds, "is_trashed = 0")
	}

	isGlobal := strings.TrimSpace(opts.SearchQuery) != "" || (opts.Category != "" && opts.Category != "all")
	if opts.ParentID != "" && !isGlobal {
		conds = append(conds, "parent_id = ?")
		args = append(args, opts.ParentID)
	}
	if opts.Category != "" && opts.Category != "all" {
		conds = append(conds, "category = ?")
		args = append(args, opts.Category)
	}
	if q := strings.TrimSpace(opts.SearchQuery); q != "" {
		esc := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(strings.ToLower(q))
		conds = append(conds, "LOWER(name) LIKE ? ESCAPE '!'")
		args = append(args, "%"+esc+"%")
	}

	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}

	var total int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM nodes"+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("vfs.listNodes: count: %w", err)
	}

	orderCol := safeSortColumn(opts.SortBy)
	orderDir := "ASC"
	if strings.EqualFold(opts.SortDir, "desc") {
		orderDir = "DESC"
	}

	query := "SELECT " + nodeSelectCols + " FROM nodes" + where +
		" ORDER BY (node_type IN ('folder','zip_folder')) DESC, " + orderCol + " " + orderDir +
		" LIMIT ? OFFSET ?"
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

// CreateFolder inserts a new folder node under parentID.
func CreateFolder(ctx context.Context, db *sql.DB, id, parentID, name string) (Node, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return Node{}, fmt.Errorf("vfs.createFolder: empty folder name")
	}
	now := time.Now().Unix()
	var p any
	if parentID != "" {
		p = parentID
	}
	const q = `
INSERT INTO nodes (
    id, parent_id, name, node_type, mime_type, category, size_bytes,
    is_trashed, created_at, updated_at
) VALUES (?, ?, ?, 'folder', 'inode/directory', 'other', 0, 0, ?, ?)`
	if _, err := db.ExecContext(ctx, q, id, p, trimmed, now, now); err != nil {
		return Node{}, fmt.Errorf("vfs.createFolder: insert: %w", err)
	}
	return GetNode(ctx, db, id)
}

// RenameOrMoveNode updates a node's name and/or parent_id.
func RenameOrMoveNode(ctx context.Context, db *sql.DB, id string, newName, newParentID *string) (Node, error) {
	current, err := GetNode(ctx, db, id)
	if err != nil {
		return Node{}, err
	}
	name := current.Name
	if newName != nil {
		trimmed := strings.TrimSpace(*newName)
		if trimmed == "" {
			return Node{}, fmt.Errorf("vfs.renameOrMove: empty name")
		}
		name = trimmed
	}
	var parent any
	if current.ParentID != nil {
		parent = *current.ParentID
	}
	if newParentID != nil {
		if *newParentID == "" {
			parent = nil
		} else {
			targetParent := *newParentID
			if targetParent == id {
				return Node{}, fmt.Errorf("ERR_INVALID_MOVE: cannot move folder into itself")
			}
			// Verify target parent exists in the same DB (prevents cross-drive or orphan parent).
			var exists int
			if err := db.QueryRowContext(ctx, `SELECT 1 FROM nodes WHERE id = ?`, targetParent).Scan(&exists); err != nil {
				return Node{}, fmt.Errorf("ERR_INVALID_MOVE: target folder not found")
			}
			// Walk ancestors of targetParent to prevent moving a folder into its own descendant.
			cur := targetParent
			seen := map[string]bool{id: true}
			for cur != "" {
				if seen[cur] {
					return Node{}, fmt.Errorf("ERR_INVALID_MOVE: cannot move folder into its own subfolder")
				}
				seen[cur] = true
				var next sql.NullString
				if err := db.QueryRowContext(ctx, `SELECT parent_id FROM nodes WHERE id = ?`, cur).Scan(&next); err != nil || !next.Valid {
					break
				}
				cur = next.String
			}
			parent = targetParent
		}
	}
	now := time.Now().Unix()
	if _, err := db.ExecContext(ctx, `UPDATE nodes SET name = ?, parent_id = ?, updated_at = ? WHERE id = ?`, name, parent, now, id); err != nil {
		return Node{}, fmt.Errorf("vfs.renameOrMove: update: %w", err)
	}
	return GetNode(ctx, db, id)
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
func RepairOrphanAndCycleNodes(ctx context.Context, db *sql.DB) (int, error) {
	if db == nil {
		return 0, nil
	}
	rootID := NormalRootID
	var hasVaultRoot int
	if db.QueryRowContext(ctx, `SELECT 1 FROM nodes WHERE id = ? LIMIT 1`, VaultRootID).Scan(&hasVaultRoot) == nil && hasVaultRoot == 1 {
		rootID = VaultRootID
	}

	rows, err := db.QueryContext(ctx, `SELECT id, parent_id FROM nodes`)
	if err != nil {
		return 0, err
	}
	parentOf := make(map[string]string)
	for rows.Next() {
		var id string
		var pid sql.NullString
		if rows.Scan(&id, &pid) == nil {
			parentOf[id] = pid.String
		}
	}
	_ = rows.Close()

	repaired := 0
	now := time.Now().Unix()
	for id, pid := range parentOf {
		if id == NormalRootID || id == VaultRootID {
			continue
		}
		broken := pid == "" || pid == id
		if !broken {
			if _, ok := parentOf[pid]; !ok {
				broken = true
			}
		}
		if !broken {
			// Cycle detection walk
			seen := map[string]bool{id: true}
			cur := pid
			for cur != "" && cur != NormalRootID && cur != VaultRootID {
				if seen[cur] {
					broken = true
					break
				}
				seen[cur] = true
				next, ok := parentOf[cur]
				if !ok {
					broken = true
					break
				}
				cur = next
			}
		}
		if broken {
			if _, err := db.ExecContext(ctx, `UPDATE nodes SET parent_id = ?, updated_at = ? WHERE id = ?`, rootID, now, id); err == nil {
				parentOf[id] = rootID
				repaired++
			}
		}
	}
	return repaired, nil
}
