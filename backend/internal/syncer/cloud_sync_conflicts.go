package syncer

const maxStoredConflicts = 200

// AddConflicts stores newly detected conflicts (capped at 200) and emits sync.conflict WS events.
func (c *CloudSync) AddConflicts(list []Conflict) {
	c.mu.Lock()
	for _, cf := range list {
		if _, exists := c.conflicts[cf.ID]; !exists && len(c.conflicts) >= maxStoredConflicts {
			var oldestKey string
			var oldestTs int64
			for k, v := range c.conflicts {
				ts := max(v.Local.CreatedAt, v.Remote.CreatedAt)
				if oldestKey == "" || ts < oldestTs {
					oldestKey = k
					oldestTs = ts
				}
			}
			if oldestKey != "" {
				delete(c.conflicts, oldestKey)
			}
		}
		c.conflicts[cf.ID] = cf
	}
	c.mu.Unlock()

	if c.emit != nil {
		for _, cf := range list {
			c.emit("sync.conflict", cf)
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
	defer c.mu.Unlock()
	cf, ok := c.conflicts[id]
	if !ok {
		return Conflict{}, ErrConflictNotFound
	}
	cf.Resolution = choice
	delete(c.conflicts, id)
	return cf, nil
}
