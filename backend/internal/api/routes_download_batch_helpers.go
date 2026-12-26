package api

import (
	"archive/zip"
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

type batchDownloadItem struct {
	node    vfs.Node
	relPath string
}

func expandDownloadNodes(ctx context.Context, db *sql.DB, nodeIDs []string) ([]batchDownloadItem, int64, string, error) {
	var items []batchDownloadItem
	var totalBytes int64
	firstLabel := ""
	seen := make(map[string]struct{})

	var walk func(id, prefix string, depth int) error
	walk = func(id, prefix string, depth int) error {
		if depth > 32 {
			return nil
		}
		if _, dup := seen[id]; dup {
			return nil
		}
		seen[id] = struct{}{}
		node, err := vfs.GetNode(ctx, db, id)
		if err != nil {
			if errors.Is(err, vfs.ErrNodeNotFound) {
				return nil
			}
			return err
		}
		cleanName := filepath.Base(strings.ReplaceAll(strings.TrimSpace(node.Name), "\\", "/"))
		if cleanName == "" || cleanName == "." || cleanName == ".." {
			cleanName = "item"
		}
		if firstLabel == "" {
			firstLabel = cleanName
		}
		rel := cleanName
		if prefix != "" {
			rel = filepath.Join(prefix, cleanName)
		}
		if node.NodeType == "folder" || node.NodeType == "zip_folder" {
			rows, err := db.QueryContext(ctx, `SELECT id FROM nodes WHERE parent_id = ? AND is_trashed = 0 ORDER BY name ASC`, node.ID)
			if err != nil {
				return err
			}
			var children []string
			for rows.Next() {
				var cid string
				if err := rows.Scan(&cid); err == nil {
					children = append(children, cid)
				}
			}
			_ = rows.Close()
			for _, cid := range children {
				if err := walk(cid, rel, depth+1); err != nil {
					return err
				}
			}
			return nil
		}
		items = append(items, batchDownloadItem{node: node, relPath: rel})
		totalBytes += node.SizeBytes
		return nil
	}

	for _, id := range nodeIDs {
		if err := walk(id, "", 0); err != nil {
			return nil, 0, "", err
		}
	}
	return items, totalBytes, firstLabel, nil
}

func zipMethodForCategory(cat string) uint16 {
	switch cat {
	case "photo", "video", "audio", "archive":
		return zip.Store
	default:
		return zip.Deflate
	}
}
