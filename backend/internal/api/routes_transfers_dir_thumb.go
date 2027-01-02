package api

import (
	"context"
	"database/sql"
	"log"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/thumbs"
)

func (s *Server) spawnAsyncMediaThumb(drive, nodeID, localPath string, isVideo bool) {
	if drive == "vault" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(s.baseCtx, 45*time.Second)
		defer cancel()
		select {
		case mediaFallbackSem <- struct{}{}:
			defer func() { <-mediaFallbackSem }()
		case <-ctx.Done():
			return
		}
		var (
			thumb []byte
			gErr  error
		)
		if isVideo {
			thumb, gErr = thumbs.ExtractVideoThumbFFmpeg(ctx, localPath)
		} else {
			thumb, gErr = thumbs.ExtractPdfThumbPdftoppm(ctx, localPath)
		}
		if gErr != nil || len(thumb) == 0 {
			return
		}
		if s.thumbCache != nil {
			s.thumbCache.Put(drive, nodeID, thumb)
		}
		s.markAsyncThumbReady(drive, nodeID, len(thumb))
		if s.thumbSync != nil {
			s.thumbSync(s.baseCtx, drive, nodeID, thumb)
		}
	}()
}

func (s *Server) markAsyncThumbReady(drive, nodeID string, thumbLen int) {
	if thumbLen <= 0 {
		return
	}
	var db *sql.DB
	if drive == "vault" {
		if s.vaultDB != nil {
			db, _ = s.vaultDB.DB()
		}
	} else if s.normalDB != nil {
		db = s.normalDB.DB()
	}
	if db != nil {
		if _, err := db.ExecContext(
			s.baseCtx,
			`UPDATE nodes SET thumb_size = ?, updated_at = MAX(COALESCE(updated_at, 0) + 1, ?) WHERE id = ? AND thumb_size = 0`,
			thumbLen, time.Now().Unix(), nodeID,
		); err != nil {
			log.Printf("aerodrive: markAsyncThumbReady(%s,%s): %v", drive, nodeID, err)
		}
	}
	if s.hub != nil {
		s.hub.Broadcast("drive.refresh", map[string]any{
			"drive":   drive,
			"node_id": nodeID,
			"reason":  "thumb_ready",
		})
	}
}
