package api

import (
	"context"
	"database/sql"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func (s *Server) tryAcquireRepackLock(drive, targetID string) (release func(), ok bool) {
	return s.tryAcquireRepackLocks(drive, targetID)
}

func (s *Server) tryAcquireRepackLocks(drive string, targetIDs ...string) (release func(), ok bool) {
	if drive == "" {
		drive = "normal"
	}
	seen := make(map[string]bool, len(targetIDs))
	keys := make([]string, 0, len(targetIDs))
	for _, id := range targetIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		k := drive + ":" + id
		if !seen[k] {
			seen[k] = true
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	if len(keys) == 0 {
		return func() {}, true
	}
	s.repackMu.Lock()
	if s.repackInFlight == nil {
		s.repackInFlight = make(map[string]struct{})
	}
	for _, k := range keys {
		if _, exists := s.repackInFlight[k]; exists {
			s.repackMu.Unlock()
			return nil, false
		}
	}
	for _, k := range keys {
		s.repackInFlight[k] = struct{}{}
	}
	s.repackMu.Unlock()
	return func() {
		s.repackMu.Lock()
		for _, k := range keys {
			delete(s.repackInFlight, k)
		}
		s.repackMu.Unlock()
	}, true
}

func resolveFolderRepackLockIDs(ctx context.Context, db *sql.DB, nodeID string) []string {
	ids := []string{nodeID}
	if db == nil {
		return ids
	}
	var blobNull sql.NullString
	if db.QueryRowContext(ctx, `SELECT blob_id FROM nodes WHERE id = ? AND is_trashed = 0`, nodeID).Scan(&blobNull) == nil && blobNull.Valid && blobNull.String != "" {
		ids = append(ids, blobNull.String)
	}
	if rows, err := db.QueryContext(ctx, `
WITH RECURSIVE tree(id) AS (
  SELECT id FROM nodes WHERE parent_id = ? AND is_trashed = 0
  UNION
  SELECT n.id FROM nodes n JOIN tree t ON n.parent_id = t.id WHERE n.is_trashed = 0
)
SELECT DISTINCT n.blob_id FROM nodes n JOIN tree t ON n.id = t.id
WHERE n.node_type = 'zip_entry' AND n.blob_id IS NOT NULL AND n.blob_id != ''`, nodeID); err == nil {
		for rows.Next() {
			var bid string
			if rows.Scan(&bid) == nil && bid != "" {
				ids = append(ids, bid)
			}
		}
		_ = rows.Close()
	}
	return ids
}

func zipSpoolDir(dataDir string) string {
	if dataDir == "" {
		return ""
	}
	return filepath.Join(dataDir, "spools")
}

func cleanupOrphanZipSpools(dataDir string) {
	dir := zipSpoolDir(dataDir)
	if dir == "" {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasPrefix(name, "aerodrive-") && strings.HasSuffix(name, ".zip") {
			if rErr := os.Remove(filepath.Join(dir, name)); rErr != nil {
				log.Printf("aerodrive: cleanup orphan spool %s: %v", name, rErr)
			}
		}
	}
}
