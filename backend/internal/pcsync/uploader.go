package pcsync

import (
	"context"
	"database/sql"
	"log"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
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
	db               *sql.DB
	upload           FileUploadFunc
	notify           func(eventType string, payload any)
	mu               sync.Mutex
	closed           bool
	active           map[string]bool
	cancelledFolders map[string]bool
	folderCancels    map[string]context.CancelFunc
	folderCtxs       map[string]context.Context
	activeCount      atomic.Int64
	sem              chan struct{}
	ctx              context.Context
	cancel           context.CancelFunc
	wg               sync.WaitGroup
}

// NewSyncUploader creates a SyncUploader with a 3-worker upload concurrency cap and shutdown ctx.
func NewSyncUploader(db *sql.DB, upload FileUploadFunc, notify func(eventType string, payload any)) *SyncUploader {
	ctx, cancel := context.WithCancel(context.Background())
	su := &SyncUploader{
		db:               db,
		upload:           upload,
		notify:           notify,
		active:           make(map[string]bool),
		cancelledFolders: make(map[string]bool),
		folderCancels:    make(map[string]context.CancelFunc),
		folderCtxs:       make(map[string]context.Context),
		sem:              make(chan struct{}, 3),
		ctx:              ctx,
		cancel:           cancel,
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

// CancelFolder cancels any in-flight uploads for folderID and tombstones it against queued workers.
func (u *SyncUploader) CancelFolder(folderID string) {
	if u == nil || folderID == "" {
		return
	}
	u.mu.Lock()
	u.cancelledFolders[folderID] = true
	if fn, ok := u.folderCancels[folderID]; ok {
		fn()
		delete(u.folderCancels, folderID)
	}
	delete(u.folderCtxs, folderID)
	u.mu.Unlock()
}

func (u *SyncUploader) isFolderCancelled(folderID string) bool {
	u.mu.Lock()
	cancelled := u.closed || u.cancelledFolders[folderID]
	u.mu.Unlock()
	return cancelled
}

func (u *SyncUploader) folderContext(folderID string) (context.Context, context.CancelFunc) {
	u.mu.Lock()
	if u.closed || u.cancelledFolders[folderID] {
		u.mu.Unlock()
		cCtx, cCancel := context.WithCancel(context.Background())
		cCancel()
		return cCtx, cCancel
	}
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

// WaitIdle waits until all active upload workers finish or ctx is done without leaking a goroutine.
func (u *SyncUploader) WaitIdle(ctx context.Context) {
	if u == nil || u.activeCount.Load() == 0 {
		return
	}
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		if u.activeCount.Load() == 0 {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// HandleFileReady skips already-synced files and invokes the real upload callback.
func (u *SyncUploader) HandleFileReady(folder SyncFolder, filePath string) {
	if u.upload == nil {
		return
	}
	info, err := os.Lstat(filePath)
	if err != nil || !info.Mode().IsRegular() {
		return
	}
	rel, err := filepath.Rel(folder.LocalPath, filePath)
	if err != nil {
		rel = filepath.Base(filePath)
	}
	rel = filepath.ToSlash(rel)

	key := folder.ID + ":" + rel
	u.mu.Lock()
	if u.closed || u.cancelledFolders[folder.ID] || u.active[key] {
		u.mu.Unlock()
		return
	}
	u.active[key] = true
	u.activeCount.Add(1)
	u.wg.Add(1)
	u.mu.Unlock()
	defer func() {
		u.mu.Lock()
		delete(u.active, key)
		u.mu.Unlock()
		u.activeCount.Add(-1)
		u.wg.Done()
	}()

	select {
	case u.sem <- struct{}{}:
		defer func() { <-u.sem }()
	case <-u.ctx.Done():
		return
	}

	if u.isFolderCancelled(folder.ID) {
		return
	}

	// Re-stat after acquiring semaphore so size/mtime match the file actually uploaded.
	info, err = os.Lstat(filePath)
	if err != nil || !info.Mode().IsRegular() {
		return
	}

	ctx, cancel := u.folderContext(folder.ID)
	defer cancel()
	if ctx.Err() != nil {
		return
	}
	if u.isAlreadySynced(ctx, folder.ID, rel, info.Size(), info.ModTime().Unix()) {
		return
	}

	var nodeID string
	var deduped bool
	var upErr error
	var snapSize int64
	var snapMtime time.Time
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
		if u.isFolderCancelled(folder.ID) {
			return
		}
		curInfo, sErr := os.Lstat(filePath)
		if sErr != nil || !curInfo.Mode().IsRegular() {
			return
		}
		snapSize = curInfo.Size()
		snapMtime = curInfo.ModTime()
		nodeID, deduped, upErr = u.upload(ctx, folder, filePath, rel, snapSize)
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
	postInfo, pErr := os.Lstat(filePath)
	if pErr != nil || !postInfo.Mode().IsRegular() || postInfo.Size() != snapSize || !postInfo.ModTime().Equal(snapMtime) {
		log.Printf("pcsync: file changed mid-upload, skipping ledger update for %s", filePath)
		return
	}
	if u.isFolderCancelled(folder.ID) {
		return
	}
	recCtx, recCancel := context.WithTimeout(context.Background(), 5*time.Second)
	rErr := u.recordSynced(recCtx, folder.ID, rel, snapSize, snapMtime.Unix(), nodeID)
	recCancel()
	if rErr != nil {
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
