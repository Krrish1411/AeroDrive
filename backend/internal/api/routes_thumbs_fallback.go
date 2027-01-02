package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

const thumbMediaFallbackCooldown = 15 * time.Second

func isThumbVideoNode(node vfs.Node) bool {
	if node.Category == "video" || strings.HasPrefix(node.MimeType, "video/") {
		return true
	}
	switch strings.ToLower(filepath.Ext(node.Name)) {
	case ".mp4", ".mkv", ".mov", ".webm", ".m4v", ".avi":
		return true
	default:
		return false
	}
}

func (s *Server) serveThumbFallback(
	w http.ResponseWriter,
	r *http.Request,
	db *sql.DB,
	drive, nodeID, contentKey string,
	blobID sql.NullString,
	masterKey []byte,
) {
	if s.blobFetcher == nil {
		writeError(w, http.StatusNotFound, "THUMB_FETCHER_UNAVAILABLE", "Blob fetcher not configured.")
		return
	}
	node, nErr := vfs.GetNode(r.Context(), db, nodeID)
	isImg := nErr == nil && (node.Category == "photo" || strings.HasPrefix(node.MimeType, "image/"))
	isPdf := nErr == nil && (node.MimeType == "application/pdf" || strings.HasSuffix(strings.ToLower(node.Name), ".pdf"))
	isVid := nErr == nil && isThumbVideoNode(node)
	if (!isImg && !isPdf && !isVid) || (drive == "vault" && (isPdf || isVid)) || node.BlobID == nil || node.SizeBytes <= 0 || node.SizeBytes > maxThumbFallbackSourceSize() {
		writeError(w, http.StatusNotFound, "THUMB_NOT_FOUND", "Thumbnail not found.")
		return
	}
	if (isVid && !hasFFmpegBinary()) || (isPdf && !hasPdftoppmBinary()) {
		writeError(w, http.StatusNotFound, "THUMB_NOT_FOUND", "Thumbnail not found."); return
	}

	key := drive + ":" + nodeID
	thumbFlightMu.Lock()
	if exp, neg := thumbNegCache[key]; neg {
		if time.Now().Before(exp) {
			thumbFlightMu.Unlock()
			writeError(w, http.StatusNotFound, "THUMB_NOT_FOUND", "Thumbnail unavailable.")
			return
		}
		delete(thumbNegCache, key)
	}
	if existing, busy := thumbFlights[key]; busy {
		existing.waiters++
		thumbFlightMu.Unlock()
		select {
		case <-existing.done:
		case <-r.Context().Done():
			thumbFlightMu.Lock()
			existing.waiters--
			if drive == "vault" && existing.waiters == 0 {
				select {
				case <-existing.done:
					clear(existing.data)
				default:
				}
			}
			thumbFlightMu.Unlock()
			return
		}
		var out []byte
		ok := existing.err == nil && len(existing.data) > 0
		if ok {
			out = append([]byte(nil), existing.data...)
		}
		thumbFlightMu.Lock()
		existing.waiters--
		if drive == "vault" && existing.waiters == 0 {
			clear(existing.data)
		}
		thumbFlightMu.Unlock()
		if ok {
			writeThumbResponse(w, drive, out)
			if drive == "vault" {
				clear(out)
			}
			return
		}
		writeError(w, http.StatusNotFound, "THUMB_NOT_FOUND", "Thumbnail not found.")
		return
	}
	call := &thumbCall{done: make(chan struct{}), waiters: 1}
	thumbFlights[key] = call
	thumbFlightMu.Unlock()

	var largeSrc bool
	finished := false
	defer func() {
		if rec := recover(); rec != nil {
			call.err = fmt.Errorf("thumbnail fallback panic: %v", rec)
			if drive == "vault" {
				clear(call.data)
			}
			call.data = nil
		}
		if !finished {
			thumbFlightMu.Lock()
			delete(thumbFlights, key)
			call.waiters--
			if drive == "vault" && call.waiters == 0 {
				clear(call.data)
			}
			thumbFlightMu.Unlock()
			close(call.done)
		}
	}()

	s.cfgMu.RLock()
	lowRAM := s.cfg.RAMCapMB > 0 && s.cfg.RAMCapMB <= 128
	s.cfgMu.RUnlock()
	queueCtx, queueCancel := context.WithTimeout(r.Context(), thumbQueueTimeout)
	if isPdf || isVid || (isImg && lowRAM) {
		select {
		case mediaFallbackSem <- struct{}{}:
			defer func() { <-mediaFallbackSem }()
		case <-queueCtx.Done():
			call.err = queueCtx.Err()
		}
	}
	if call.err == nil {
		select {
		case thumbFetchSem <- struct{}{}:
			defer func() { <-thumbFetchSem }()
		case <-queueCtx.Done():
			call.err = queueCtx.Err()
		}
	}
	queueCancel()

	// Detach singleflight leader context so other waiters don't fail if the first caller disconnects.
	fetchCtx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), thumbFetchTimeout)
	defer cancel()
	startEpoch := s.VaultEpoch()

	if call.err == nil {
		var thumbBytes []byte
		var gErr error
		thumbBytes, largeSrc, call.err, gErr = s.generateThumbFallbackBytes(fetchCtx, db, node, drive, isPdf, isVid, lowRAM, masterKey)
		if call.err == nil && gErr == nil && len(thumbBytes) > 0 {
			if drive == "vault" {
				s.vaultStateMu.Lock()
				locked := s.VaultEpoch() != startEpoch || (s.vaultHolder != nil && !s.vaultHolder.IsUnlocked())
				if locked {
					s.vaultStateMu.Unlock()
					clear(thumbBytes)
					call.err = crypto.ErrVaultLocked
				} else {
					call.data = thumbBytes
					if s.thumbCache != nil {
						s.thumbCache.Put(drive, nodeID, call.data)
					}
					s.vaultStateMu.Unlock()
				}
			} else {
				call.data = thumbBytes
				if s.thumbCache != nil {
					if contentKey != "" {
						s.thumbCache.PutByKey(contentKey, call.data, sniffThumbMIME(call.data))
					} else {
						s.thumbCache.Put(drive, nodeID, call.data)
					}
				}
			}
			if call.err == nil && s.thumbSync != nil && (!blobID.Valid || blobID.String == "") {
				cp := append([]byte(nil), call.data...)
				go func(ep uint64) {
					if drive == "vault" {
						defer clear(cp)
						if s.VaultEpoch() != ep || s.vaultHolder == nil || !s.vaultHolder.IsUnlocked() {
							return
						}
					}
					s.thumbSync(s.baseCtx, drive, nodeID, cp)
				}(startEpoch)
			}
		}
	}

	if largeSrc {
		triggerLargeThumbGC()
	}
	finished = true
	thumbFlightMu.Lock()
	delete(thumbFlights, key)
	thumbFlightMu.Unlock()
	close(call.done)
	if !s.IsOffline() {
		ttl := thumbNegTTL
		if isPdf || isVid { ttl = thumbMediaFallbackCooldown }
		if (call.err == nil && len(call.data) == 0) || (call.err != nil && !errors.Is(call.err, context.Canceled) && !errors.Is(call.err, context.DeadlineExceeded) && !errors.Is(call.err, crypto.ErrVaultLocked)) {
			recordThumbNeg(key, ttl)
		}
	}

	var out []byte
	ok := call.err == nil && len(call.data) > 0
	if ok {
		out = append([]byte(nil), call.data...)
	}
	thumbFlightMu.Lock()
	call.waiters--
	if drive == "vault" && call.waiters == 0 {
		clear(call.data)
	}
	thumbFlightMu.Unlock()

	if ok {
		writeThumbResponse(w, drive, out)
		if drive == "vault" {
			clear(out)
		}
		return
	}
	writeError(w, http.StatusNotFound, "THUMB_NOT_FOUND", "Thumbnail not found.")
}
