package vfs

import (
	"context"
	"database/sql"
	"strings"
)

func populateNodePaths(ctx context.Context, db *sql.DB, items []Node) {
	type parentMeta struct {
		name     string
		parentID string
	}
	cache := make(map[string]parentMeta)
	lookup := func(id string) (parentMeta, bool) {
		if id == "" || id == NormalRootID || id == VaultRootID {
			return parentMeta{}, false
		}
		if m, ok := cache[id]; ok {
			return m, true
		}
		var name string
		var pid sql.NullString
		if err := db.QueryRowContext(ctx, `SELECT name, parent_id FROM nodes WHERE id = ?`, id).Scan(&name, &pid); err != nil {
			return parentMeta{}, false
		}
		m := parentMeta{name: name, parentID: pid.String}
		cache[id] = m
		return m, true
	}
	for i := range items {
		if items[i].ParentID == nil || *items[i].ParentID == "" || *items[i].ParentID == NormalRootID || *items[i].ParentID == VaultRootID {
			items[i].Path = "/"
			continue
		}
		var parts []string
		seen := make(map[string]bool)
		cur := *items[i].ParentID
		truncated := false
		for len(parts) < 128 && cur != "" && !seen[cur] {
			seen[cur] = true
			m, ok := lookup(cur)
			if !ok {
				break
			}
			parts = append(parts, m.name)
			cur = m.parentID
		}
		if len(parts) == 128 && cur != "" && cur != NormalRootID && cur != VaultRootID && !seen[cur] {
			truncated = true
		}
		if len(parts) == 0 {
			items[i].Path = "/"
			continue
		}
		for l, r := 0, len(parts)-1; l < r; l, r = l+1, r-1 {
			parts[l], parts[r] = parts[r], parts[l]
		}
		if truncated {
			items[i].Path = ".../" + strings.Join(parts, "/")
		} else {
			items[i].Path = "/" + strings.Join(parts, "/")
		}
	}
}
