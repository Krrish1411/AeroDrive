//go:build linux && !android && (amd64 || arm64)

package mount

import (
	"io"
	"sync"
	"time"

	"github.com/google/uuid"
)

type fuseProgressReader struct {
	r        io.Reader
	jobID    string
	drive    string
	name     string
	total    int64
	report   func(map[string]any)
	mu       sync.Mutex
	done     int64
	startAt  time.Time
	lastEmit time.Time
}

func wrapFuseProgressReader(
	r io.Reader,
	drive, name string,
	total int64,
	report func(map[string]any),
) (io.Reader, func(err error)) {
	if report == nil {
		return r, func(error) {}
	}
	now := time.Now()
	pr := &fuseProgressReader{
		r:        r,
		jobID:    "fuse-" + uuid.NewString(),
		drive:    drive,
		name:     name,
		total:    total,
		report:   report,
		startAt:  now,
		lastEmit: now,
	}
	report(map[string]any{
		"job_id":      pr.jobID,
		"drive":       drive,
		"name":        name,
		"direction":   "upload",
		"phase":       "uploading",
		"status":      "running",
		"bytes_done":  int64(0),
		"bytes_total": total,
		"speed_bps":   int64(0),
		"parts_done":  0,
		"parts_total": 1,
	})
	return pr, func(err error) {
		if err != nil {
			pr.mu.Lock()
			done := pr.done
			pr.mu.Unlock()
			report(map[string]any{
				"job_id":      pr.jobID,
				"drive":       drive,
				"name":        name,
				"direction":   "upload",
				"phase":       "failed",
				"status":      "failed",
				"bytes_done":  done,
				"bytes_total": total,
				"speed_bps":   int64(0),
				"parts_done":  0,
				"parts_total": 1,
				"error_msg":   err.Error(),
			})
			return
		}
		report(map[string]any{
			"job_id":      pr.jobID,
			"drive":       drive,
			"name":        name,
			"direction":   "upload",
			"phase":       "completed",
			"status":      "completed",
			"bytes_done":  total,
			"bytes_total": total,
			"speed_bps":   int64(0),
			"parts_done":  1,
			"parts_total": 1,
		})
	}
}

func (p *fuseProgressReader) Read(buf []byte) (int, error) {
	n, err := p.r.Read(buf)
	if n > 0 {
		p.mu.Lock()
		p.done += int64(n)
		now := time.Now()
		if now.Sub(p.lastEmit) >= 150*time.Millisecond {
			p.lastEmit = now
			elapsed := now.Sub(p.startAt).Seconds()
			var speed int64
			if elapsed > 0 {
				speed = int64(float64(p.done) / elapsed)
			}
			done := p.done
			p.mu.Unlock()
			p.report(map[string]any{
				"job_id":      p.jobID,
				"drive":       p.drive,
				"name":        p.name,
				"direction":   "upload",
				"phase":       "uploading",
				"status":      "running",
				"bytes_done":  done,
				"bytes_total": p.total,
				"speed_bps":   speed,
				"parts_done":  0,
				"parts_total": 1,
			})
		} else {
			p.mu.Unlock()
		}
	}
	return n, err
}
