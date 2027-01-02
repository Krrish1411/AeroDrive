package api

import (
	"context"
	"os"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

type cappedTempWriter struct {
	f        *os.File
	written  int64
	limit    int64
	overflow bool
}

func (c *cappedTempWriter) Write(p []byte) (int, error) {
	if c.f == nil || c.overflow {
		return len(p), nil
	}
	if c.written+int64(len(p)) > c.limit {
		c.overflow = true
		_ = c.f.Close()
		c.f = nil
		return len(p), nil
	}
	n, err := c.f.Write(p)
	c.written += int64(n)
	if err != nil {
		// Gracefully skip optional local video thumbnail extraction on /tmp ENOSPC or write failure.
		c.overflow = true
		_ = c.f.Close()
		c.f = nil
		return len(p), nil
	}
	return n, nil
}

type activeTransfer struct {
	drive  string
	cancel context.CancelFunc
}

func (s *Server) isTransferActive(jobID string) bool {
	if jobID == "" {
		return false
	}
	s.transfersMu.Lock()
	_, ok := s.activeTransfers[jobID]
	s.transfersMu.Unlock()
	return ok
}

func (s *Server) registerTransferCancel(jobID string, cancel context.CancelFunc) {
	s.registerDriveTransferCancel(jobID, "normal", cancel)
}

func (s *Server) registerDriveTransferCancel(jobID, drive string, cancel context.CancelFunc) {
	if jobID == "" || cancel == nil {
		return
	}
	if drive == "" {
		drive = "normal"
	}
	s.transfersMu.Lock()
	if s.activeTransfers == nil {
		s.activeTransfers = make(map[string]activeTransfer)
	}
	var prevCancel context.CancelFunc
	if prev, exists := s.activeTransfers[jobID]; exists && prev.cancel != nil {
		prevCancel = prev.cancel
	}
	s.activeTransfers[jobID] = activeTransfer{drive: drive, cancel: cancel}
	s.transfersMu.Unlock()
	if prevCancel != nil {
		prevCancel()
	}
}

func (s *Server) activeDriveTransferCount(drive string) int {
	if drive == "" {
		drive = "normal"
	}
	s.transfersMu.Lock()
	defer s.transfersMu.Unlock()
	count := 0
	for _, t := range s.activeTransfers {
		if t.drive == drive {
			count++
		}
	}
	return count
}

func (s *Server) cancelDriveTransfers(drive string) int {
	if drive == "" {
		drive = "normal"
	}
	s.transfersMu.Lock()
	var toCancel []context.CancelFunc
	for _, t := range s.activeTransfers {
		if t.drive == drive && t.cancel != nil {
			toCancel = append(toCancel, t.cancel)
		}
	}
	s.transfersMu.Unlock()
	for _, fn := range toCancel {
		fn()
	}
	return len(toCancel)
}

func (s *Server) unregisterTransferCancel(jobID string) {
	if jobID == "" {
		return
	}
	s.transfersMu.Lock()
	delete(s.activeTransfers, jobID)
	s.transfersMu.Unlock()
	if s.pauseGate != nil {
		s.pauseGate.ClearJob(jobID)
	}
}

func (s *Server) abortIfCancelledWithOrphanCleanup(ctx context.Context, cID, mID int64) bool {
	if ctx.Err() == nil {
		return false
	}
	if cID != 0 && mID > 0 {
		base := s.baseCtx
		if base == nil {
			base = context.Background()
		}
		delCtx, delCancel := context.WithTimeout(base, 5*time.Second)
		s.deleteTelegramBlobs(delCtx, []vfs.TelegramBlobRef{{ChannelID: cID, MessageID: mID}})
		delCancel()
	}
	return true
}
