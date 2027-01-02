package pcsync

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	SyncModeIndividual    = "individual"
	SyncModeInitialBundle = "initial_bundle"
)

// FileUploadFunc uploads a single local file into the given remote folder.
// It returns (nodeID, deduped, error).
type FileUploadFunc func(ctx context.Context, folder SyncFolder, filePath, relPath string, size int64) (string, bool, error)

// SyncUploader tracks already-synced files per watched folder and drives bounded real uploads.
type SyncUploader struct {
	db     *sql.DB
	upload FileUploadFunc
	notify func(eventType string, payload any)
	mu            sync.Mutex
	closed        bool
	active        map[string]bool
	folderCancels map[string]context.CancelFunc
	folderCtxs    map[string]context.Context
	sem           chan struct{}
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// NewSyncUploader creates a SyncUploader with a 3-worker upload concurrency cap and shutdown ctx.
func NewSyncUploader(db *sql.DB, upload FileUploadFunc, notify func(eventType string, payload any)) *SyncUploader {
	ctx, cancel := context.WithCancel(context.Background())
	su := &SyncUploader{
		db:     db,
		upload: upload,
		notify: notify,
		active:        make(map[string]bool),
		folderCancels: make(map[string]context.CancelFunc),
		folderCtxs:    make(map[string]context.Context),
		sem:           make(chan struct{}, 3),
		ctx:    ctx,
		cancel: cancel,
	}
	su.ensureTables(ctx)
	return su
}

// Close cancels in-flight uploads and waits for active workers to exit.
func (u *SyncUploader) Close() {
	if u == nil {
		return
	}
	u.mu.Lock()
	u.closed = true
	u.mu.Unlock()
	u.cancel()
	u.wg.Wait()
}

// CancelFolder cancels any in-flight uploads for folderID.
func (u *SyncUploader) CancelFolder(folderID string) {
	if u == nil || folderID == "" {
		return
	}
	u.mu.Lock()
	if fn, ok := u.folderCancels[folderID]; ok {
		fn()
		delete(u.folderCancels, folderID)
	}
	delete(u.folderCtxs, folderID)
	u.mu.Unlock()
}

func (u *SyncUploader) folderContext(folderID string) (context.Context, context.CancelFunc) {
	u.mu.Lock()
	parentCtx, ok := u.folderCtxs[folderID]
	if !ok || parentCtx.Err() != nil {
		if prevCancel, has := u.folderCancels[folderID]; has && prevCancel != nil {
			prevCancel()
		}
		var cancel context.CancelFunc
		parentCtx, cancel = context.WithCancel(u.ctx)
		u.folderCancels[folderID] = cancel
		u.folderCtxs[folderID] = parentCtx
	}
	u.mu.Unlock()
	return context.WithTimeout(parentCtx, 20*time.Minute)
}

// WaitIdle waits until all active upload workers finish or ctx is done.
func (u *SyncUploader) WaitIdle(ctx context.Context) {
	if u == nil {
		return
	}
	done := make(chan struct{})
	go func() {
		u.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

// ClearFolderState deletes tracked file and mode rows for folderID.
func (u *SyncUploader) ClearFolderState(ctx context.Context, folderID string) {
	if u == nil || u.db == nil || folderID == "" {
		return
	}
	if _, err := u.db.ExecContext(ctx, `DELETE FROM sync_folder_files WHERE folder_id = ?`, folderID); err != nil {
		log.Printf("pcsync: clear sync_folder_files (%s): %v", folderID, err)
	}
	if _, err := u.db.ExecContext(ctx, `DELETE FROM sync_folder_modes WHERE folder_id = ?`, folderID); err != nil {
		log.Printf("pcsync: clear sync_folder_modes (%s): %v", folderID, err)
	}
}

func (u *SyncUploader) ensureTables(ctx context.Context) {
	if u.db == nil {
		return
	}
	_, _ = u.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS sync_folder_files (
	folder_id TEXT NOT NULL,
	rel_path TEXT NOT NULL,
	size_bytes INTEGER NOT NULL,
	mtime_unix INTEGER NOT NULL,
	node_id TEXT NOT NULL,
	synced_at INTEGER NOT NULL,
	PRIMARY KEY (folder_id, rel_path)
)`)
	_, _ = u.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS sync_folder_modes (
	folder_id TEXT PRIMARY KEY,
	sync_mode TEXT NOT NULL DEFAULT 'individual'
)`)
}

// GetSyncMode returns the configured sync mode for a folder ("individual" by default).
func (u *SyncUploader) GetSyncMode(ctx context.Context, folderID string) string {
	if u.db == nil || folderID == "" {
		return SyncModeIndividual
	}
	var mode string
	if err := u.db.QueryRowContext(ctx, `SELECT sync_mode FROM sync_folder_modes WHERE folder_id = ?`, folderID).Scan(&mode); err == nil {
		if mode == SyncModeInitialBundle {
			return SyncModeInitialBundle
		}
	}
	return SyncModeIndividual
}

// SetSyncMode persists the sync mode for a watched folder.
func (u *SyncUploader) SetSyncMode(ctx context.Context, folderID, mode string) error {
	if u.db == nil {
		return fmt.Errorf("pcsync.setSyncMode: nil db")
	}
	if mode != SyncModeInitialBundle {
		mode = SyncModeIndividual
	}
	_, err := u.db.ExecContext(ctx, `
INSERT INTO sync_folder_modes (folder_id, sync_mode) VALUES (?, ?)
ON CONFLICT(folder_id) DO UPDATE SET sync_mode = excluded.sync_mode`, folderID, mode)
	return err
}

func (u *SyncUploader) isAlreadySynced(ctx context.Context, folderID, relPath string, size, mtime int64) bool {
	if u.db == nil {
		return false
	}
	var prevSize, prevMtime int64
	err := u.db.QueryRowContext(ctx, `
SELECT size_bytes, mtime_unix FROM sync_folder_files WHERE folder_id = ? AND rel_path = ?`, folderID, relPath).Scan(&prevSize, &prevMtime)
	return err == nil && prevSize == size && prevMtime == mtime
}

func (u *SyncUploader) recordSynced(ctx context.Context, folderID, relPath string, size, mtime int64, nodeID string) error {
	if u.db == nil {
		return nil
	}
	_, err := u.db.ExecContext(ctx, `
INSERT INTO sync_folder_files (folder_id, rel_path, size_bytes, mtime_unix, node_id, synced_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(folder_id, rel_path) DO UPDATE SET
	size_bytes = excluded.size_bytes,
	mtime_unix = excluded.mtime_unix,
	node_id = excluded.node_id,
	synced_at = excluded.synced_at`, folderID, relPath, size, mtime, nodeID, time.Now().Unix())
	return err
}

// HandleFileReady skips already-synced files and invokes the real upload callback.
func (u *SyncUploader) HandleFileReady(folder SyncFolder, filePath string) {
	if u.upload == nil {
		return
	}
	info, err := os.Lstat(filePath)
	if err != nil || info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return
	}
	rel, err := filepath.Rel(folder.LocalPath, filePath)
	if err != nil {
		rel = filepath.Base(filePath)
	}
	rel = filepath.ToSlash(rel)

	key := folder.ID + ":" + rel
	u.mu.Lock()
	if u.closed || u.active[key] {
		u.mu.Unlock()
		return
	}
	u.active[key] = true
	u.wg.Add(1)
	u.mu.Unlock()
	defer func() {
		u.mu.Lock()
		delete(u.active, key)
		u.mu.Unlock()
		u.wg.Done()
	}()

	select {
	case u.sem <- struct{}{}:
		defer func() { <-u.sem }()
	case <-u.ctx.Done():
		return
	}

	// Re-stat after acquiring semaphore so size/mtime match the file actually uploaded.
	info, err = os.Lstat(filePath)
	if err != nil || info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return
	}

	ctx, cancel := u.folderContext(folder.ID)
	defer cancel()
	if u.isAlreadySynced(ctx, folder.ID, rel, info.Size(), info.ModTime().Unix()) {
		return
	}

	var nodeID string
	var deduped bool
	var upErr error
	backoffs := []time.Duration{0, 3 * time.Second, 9 * time.Second}
	for attempt, wait := range backoffs {
		if wait > 0 {
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
		nodeID, deduped, upErr = u.upload(ctx, folder, filePath, rel, info.Size())
		if upErr == nil || ctx.Err() != nil {
			break
		}
		log.Printf("pcsync: upload attempt %d failed for %s: %v", attempt+1, filePath, upErr)
	}
	if upErr != nil {
		log.Printf("pcsync: upload failed for %s: %v", filePath, upErr)
		if u.notify != nil {
			u.notify("pcsync.error", map[string]any{"folder_id": folder.ID, "path": rel, "error": upErr.Error()})
		}
		return
	}
	if rErr := u.recordSynced(ctx, folder.ID, rel, info.Size(), info.ModTime().Unix(), nodeID); rErr != nil {
		log.Printf("pcsync: recordSynced failed for %s: %v", filePath, rErr)
	}
	if u.notify != nil {
		u.notify("pcsync.file_ready", map[string]any{
			"folder_id": folder.ID,
			"path":      rel,
			"node_id":   nodeID,
			"deduped":   deduped,
		})
	}
}
