package syncer

import (
	"database/sql"
	"encoding/json"
	"log"
	"time"
)

const maxStoredConflicts = 200

// SetConflictDB attaches local_state.db to persist unresolved sync conflicts across restarts.
func (c *CloudSync) SetConflictDB(db *sql.DB) {
	if db == nil {
		return
	}
	_, _ = db.Exec(`CREATE TABLE IF NOT EXISTS sync_conflicts (
		id TEXT PRIMARY KEY,
		drive TEXT NOT NULL,
		row_id TEXT NOT NULL,
		payload_json TEXT NOT NULL,
		updated_at INTEGER NOT NULL
	)`)
	rows, err := db.Query(`SELECT payload_json FROM sync_conflicts`)
	loaded := make(map[string]Conflict)
	if err == nil {
		for rows.Next() {
			var raw string
			if rows.Scan(&raw) == nil {
				var cf Conflict
				if json.Unmarshal([]byte(raw), &cf) == nil && cf.ID != "" {
					loaded[cf.ID] = cf
				}
			}
		}
		_ = rows.Close()
	}
	c.mu.Lock()
	c.conflictDB = db
	for k, v := range loaded {
		if _, exists := c.conflicts[k]; !exists {
			c.conflicts[k] = v
		}
	}
	c.mu.Unlock()
}

// AddConflicts stores newly detected conflicts (persisted when conflictDB is set),
// emits sync.conflict WS events, and signals overflow when >200 unresolved conflicts exist.
func (c *CloudSync) AddConflicts(list []Conflict) {
	c.mu.Lock()
	db := c.conflictDB
	overflow := false
	accepted := make([]Conflict, 0, len(list))
	for _, cf := range list {
		if _, exists := c.conflicts[cf.ID]; !exists && len(c.conflicts) >= maxStoredConflicts {
			overflow = true
			log.Printf("syncer: conflict store exceeded %d unresolved entries; preserving existing conflicts and flagging overflow", maxStoredConflicts)
			continue
		}
		c.conflicts[cf.ID] = cf
		accepted = append(accepted, cf)
	}
	c.mu.Unlock()

	if db != nil && len(accepted) > 0 {
		now := time.Now().Unix()
		if tx, err := db.Begin(); err == nil {
			for _, cf := range accepted {
				if raw, mErr := json.Marshal(cf); mErr == nil {
					_, _ = tx.Exec(`INSERT OR REPLACE INTO sync_conflicts (id, drive, row_id, payload_json, updated_at) VALUES (?, ?, ?, ?, ?)`,
						cf.ID, cf.Drive, cf.RowID, string(raw), now)
				}
			}
			_ = tx.Commit()
		} else {
			log.Printf("syncer: persist conflicts begin tx failed: %v", err)
		}
	}

	if c.emit != nil {
		for _, cf := range accepted {
			c.emit("sync.conflict", cf)
		}
		if overflow {
			c.emit("sync.conflict_overflow", map[string]any{"cap": maxStoredConflicts})
		}
	}
}

// ListConflicts returns all unresolved conflicts.
func (c *CloudSync) ListConflicts() []Conflict {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]Conflict, 0, len(c.conflicts))
	for _, cf := range c.conflicts {
		out = append(out, cf)
	}
	return out
}

// Resolve marks and removes a conflict after validating choice.
func (c *CloudSync) Resolve(id, choice string) (Conflict, error) {
	if err := ValidateResolution(choice); err != nil {
		return Conflict{}, err
	}
	c.mu.Lock()
	cf, ok := c.conflicts[id]
	if !ok {
		c.mu.Unlock()
		return Conflict{}, ErrConflictNotFound
	}
	cf.Resolution = choice
	delete(c.conflicts, id)
	db := c.conflictDB
	c.mu.Unlock()
	if db != nil {
		_, _ = db.Exec(`DELETE FROM sync_conflicts WHERE id = ?`, id)
	}
	return cf, nil
}
