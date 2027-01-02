package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/krrish1411/aerodrive/backend/internal/engine"
)

type individualDownloadJob struct {
	item   batchDownloadItem
	jobID  string
	ctx    context.Context
	cancel context.CancelFunc
}

func (s *Server) startIndividualBatchDownloads(
	parentCtx context.Context,
	db *sql.DB,
	drive string,
	destRoot string,
	items []batchDownloadItem,
	masterKey []byte,
) []map[string]any {
	jobs := make([]individualDownloadJob, 0, len(items))
	jobSpecs := make([]map[string]any, 0, len(items))
	for _, item := range items {
		itemJobID := fmt.Sprintf("dl-%s", uuid.NewString()[:8])
		itemCtx, itemCancel := context.WithCancel(parentCtx)
		s.registerDriveTransferCancel(itemJobID, drive, itemCancel)
		jobs = append(jobs, individualDownloadJob{item: item, jobID: itemJobID, ctx: itemCtx, cancel: itemCancel})
		jobSpecs = append(jobSpecs, map[string]any{
			"job_id":     itemJobID,
			"name":       filepath.Base(item.relPath),
			"size_bytes": item.node.SizeBytes,
			"drive":      drive,
		})
	}

	go func() {
		jobCh := make(chan individualDownloadJob)
		var wg sync.WaitGroup
		workers := 2
		if len(jobs) < workers {
			workers = len(jobs)
		}
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for j := range jobCh {
					if j.ctx.Err() != nil {
						s.hub.Broadcast("transfer.progress", map[string]any{
							"job_id": j.jobID, "name": filepath.Base(j.item.relPath), "drive": drive, "direction": "download",
							"bytes_done": 0, "bytes_total": j.item.node.SizeBytes, "speed_bps": 0,
							"parts_done": 0, "parts_total": 1, "phase": "cancelled", "status": "cancelled",
						})
						j.cancel()
						s.unregisterTransferCancel(j.jobID)
						continue
					}
					s.runIndividualDownloadFile(j, db, drive, destRoot, masterKey)
					j.cancel()
					s.unregisterTransferCancel(j.jobID)
				}
			}()
		}
		for _, job := range jobs {
			s.hub.Broadcast("transfer.progress", map[string]any{
				"job_id": job.jobID, "name": filepath.Base(job.item.relPath), "drive": drive, "direction": "download",
				"bytes_done": 0, "bytes_total": job.item.node.SizeBytes, "speed_bps": 0,
				"parts_done": 0, "parts_total": 1, "phase": "queued", "status": "queued",
			})
			jobCh <- job
		}
		close(jobCh)
		wg.Wait()
		clear(masterKey)
		s.ramPurger.PurgeNow(false)
		runtime.GC()
	}()

	return jobSpecs
}

func (s *Server) runIndividualDownloadFile(j individualDownloadJob, db *sql.DB, drive, destRoot string, masterKey []byte) {
	name := filepath.Base(j.item.relPath)
	total := j.item.node.SizeBytes
	emit := func(done, speed int64, status, errMsg string) {
		p := map[string]any{
			"job_id": j.jobID, "name": name, "drive": drive, "direction": "download",
			"bytes_done": done, "bytes_total": total, "speed_bps": speed,
			"parts_done": 0, "parts_total": 1, "phase": status, "status": status,
		}
		if status == "completed" {
			p["parts_done"] = 1
		}
		if errMsg != "" {
			p["error_msg"] = errMsg
		}
		s.hub.Broadcast("transfer.progress", p)
	}

	emit(0, 0, "running", "")
	rawDest, err := verifyDestContainmentNoSymlink(destRoot, j.item.relPath)
	if err != nil {
		emit(0, 0, "failed", err.Error())
		return
	}
	if err := os.MkdirAll(filepath.Dir(rawDest), 0o755); err != nil {
		emit(0, 0, "failed", err.Error())
		return
	}
	fullDest, tmp, f, err := reserveDownloadPath(filepath.Dir(rawDest), sanitizeDownloadFilename(filepath.Base(rawDest)))
	if err != nil {
		emit(0, 0, "failed", err.Error())
		return
	}
	var off int64
	rem := total
	startTime := time.Now()
	lastEmit := time.Time{}
	for rem > 0 {
		if pErr := s.pauseGate.WaitIfPaused(j.ctx, j.jobID, func(paused bool) {
			if paused {
				emit(off, 0, "paused", "")
			} else {
				emit(off, 0, "running", "")
			}
		}); pErr != nil {
			_ = f.Close(); _ = os.Remove(tmp)
			if errors.Is(pErr, context.Canceled) || j.ctx.Err() == context.Canceled {
				emit(off, 0, "cancelled", "")
			} else {
				emit(off, 0, "failed", pErr.Error())
			}
			return
		}
		cl := int64(engine.ChunkSize)
		if rem < cl {
			cl = rem
		}
		chunk, rErr := engine.ReadNodeRangeDB(j.ctx, db, j.item.node, s.blobFetcher, masterKey, off, cl)
		if rErr != nil || len(chunk) == 0 {
			_ = f.Close(); _ = os.Remove(tmp)
			if rErr != nil && (errors.Is(rErr, context.Canceled) || j.ctx.Err() == context.Canceled) {
				emit(off, 0, "cancelled", "")
				return
			}
			msg := "empty response from Telegram"
			if rErr != nil {
				msg = rErr.Error()
			}
			emit(off, 0, "failed", msg)
			return
		}
		_, wErr := f.Write(chunk)
		n := int64(len(chunk))
		clear(chunk)
		if wErr != nil {
			_ = f.Close(); _ = os.Remove(tmp)
			emit(off, 0, "failed", wErr.Error())
			return
		}
		off += n
		rem -= n
		if now := time.Now(); rem == 0 || now.Sub(lastEmit) >= 250*time.Millisecond {
			elapsed := now.Sub(startTime).Seconds()
			var speed int64
			if elapsed > 0.05 {
				speed = int64(float64(off) / elapsed)
			}
			emit(off, speed, "running", "")
			lastEmit = now
		}
	}
	if sErr := f.Sync(); sErr != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		emit(off, 0, "failed", sErr.Error())
		return
	}
	if cErr := f.Close(); cErr != nil {
		_ = os.Remove(tmp)
		emit(off, 0, "failed", cErr.Error())
		return
	}
	if rErr := os.Rename(tmp, fullDest); rErr != nil {
		_ = os.Remove(tmp)
		emit(off, 0, "failed", rErr.Error())
		return
	}
	emit(off, 0, "completed", "")
}
