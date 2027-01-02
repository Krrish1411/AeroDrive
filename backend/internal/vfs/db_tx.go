package vfs

import (
	"context"
	"database/sql"
	"sync"
)

var (
	dbWriteMuMap   sync.Map // map[*sql.DB]*sync.Mutex
	dbWriteMuGuard sync.Mutex
)

func getDBWriteMu(db *sql.DB) *sync.Mutex {
	if mu, ok := dbWriteMuMap.Load(db); ok {
		return mu.(*sync.Mutex)
	}
	dbWriteMuGuard.Lock()
	defer dbWriteMuGuard.Unlock()
	if mu, ok := dbWriteMuMap.Load(db); ok {
		return mu.(*sync.Mutex)
	}
	mu := &sync.Mutex{}
	dbWriteMuMap.Store(db, mu)
	return mu
}

// EvictDBWriteMu removes a closed *sql.DB entry from the per-DB write mutex map.
func EvictDBWriteMu(db *sql.DB) {
	if db == nil {
		return
	}
	dbWriteMuMap.Delete(db)
}

// WithImmediateWriteTx serializes write transactions per *sql.DB to avoid WAL
// SQLITE_BUSY_SNAPSHOT read-to-write upgrade failures under concurrent writers.
func WithImmediateWriteTx(ctx context.Context, db *sql.DB, fn func(tx *sql.Tx) error) error {
	mu := getDBWriteMu(db)
	mu.Lock()
	defer mu.Unlock()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}
