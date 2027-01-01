package api

import (
	"context"
	"database/sql"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/tg"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func (s *Server) opsMsgMetaKey(drive, nodeID string) string {
	if drive == "" {
		drive = "normal"
	}
	return "ops_msg:" + drive + ":" + nodeID
}

func (s *Server) loadStorageChannelID(ctx context.Context) int64 {
	if s == nil || s.normalDB == nil || s.normalDB.DB() == nil {
		return 0
	}
	var raw string
	if s.normalDB.DB().QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, tg.MetaStorageChannelID).Scan(&raw) != nil {
		return 0
	}
	id, _ := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	return id
}

func buildUploadDisplayPath(ctx context.Context, db *sql.DB, parentID, name string) string {
	cleanName := strings.TrimSpace(name)
	if db == nil || parentID == "" || parentID == vfs.NormalRootID || parentID == vfs.VaultRootID {
		return "/" + cleanName
	}
	parts := make([]string, 0, 8)
	cur := parentID
	seen := make(map[string]bool, 8)
	for depth := 0; depth < 16 && cur != "" && cur != vfs.NormalRootID && cur != vfs.VaultRootID; depth++ {
		if seen[cur] {
			break
		}
		seen[cur] = true
		var pName string
		var nextParent sql.NullString
		err := db.QueryRowContext(ctx, `SELECT name, parent_id FROM nodes WHERE id = ?`, cur).Scan(&pName, &nextParent)
		if err != nil {
			break
		}
		if trimmed := strings.TrimSpace(pName); trimmed != "" {
			parts = append(parts, trimmed)
		}
		if !nextParent.Valid {
			break
		}
		cur = nextParent.String
	}
	// Reverse folder segments into top-down path order.
	for i, j := 0, len(parts)-1; i < j; i, j = i+1, j-1 {
		parts[i], parts[j] = parts[j], parts[i]
	}
	if len(parts) == 0 {
		return "/" + cleanName
	}
	return "/" + strings.Join(parts, "/") + "/" + cleanName
}

func attachNodeUploadCaption(ctx context.Context, db *sql.DB, drive string, vaultMK []byte, meta tg.CaptionMeta) context.Context {
	if drive == "vault" {
		if len(vaultMK) != 32 {
			log.Printf("aerodrive.caption: missing 32-byte vault key for node=%s", meta.NodeID)
			return tg.WithUploadCaption(ctx, "ADV1:fallback")
		}
		capStr, err := tg.EncodeVaultCaption(meta, vaultMK)
		if err == nil && capStr != "" {
			return tg.WithUploadCaption(ctx, capStr)
		}
		log.Printf("aerodrive.caption: vault ADV1 encode failed for node=%s: %v", meta.NodeID, err)
		minimal := tg.CaptionMeta{Version: 1, NodeID: meta.NodeID, NodeType: meta.NodeType, Size: meta.Size}
		if capStr2, err2 := tg.EncodeVaultCaption(minimal, vaultMK); err2 == nil && capStr2 != "" {
			return tg.WithUploadCaption(ctx, capStr2)
		}
		return tg.WithUploadCaption(ctx, "ADV1:fallback")
	}
	meta.Path = buildUploadDisplayPath(ctx, db, meta.ParentID, meta.Name)
	capStr := tg.EncodeNormalCaption(meta)
	if capStr == "" {
		return ctx
	}
	return tg.WithUploadCaption(ctx, capStr)
}

func (s *Server) emitOpsEventAsync(drive, op, nodeID, newName, newParentID string) {
	s.emitOpsRawAsync(drive, tg.OpsEvent{
		Op:          op,
		Drive:       drive,
		NodeID:      nodeID,
		NewName:     newName,
		NewParentID: newParentID,
		Timestamp:   time.Now().Unix(),
	}, nodeID)
}

const maxEncodedOpsLen = 950

// ChunkMkdirTreeOps splits folder nodes into batches whose encoded OpsEvent length
// stays safely within maxEncodedOpsLen (<= 950 chars, under Telegram's 1024-char cap).
func ChunkMkdirTreeOps(drive string, nodes []tg.OpsFolderNode, ts int64, sizeKey []byte) [][]tg.OpsFolderNode {
	if len(nodes) == 0 {
		return nil
	}
	var batches [][]tg.OpsFolderNode
	batch := make([]tg.OpsFolderNode, 0, 6)
	for _, n := range nodes {
		cand := make([]tg.OpsFolderNode, len(batch)+1)
		copy(cand, batch)
		cand[len(batch)] = n
		enc, err := tg.EncodeOpsEvent(tg.OpsEvent{
			Op: "mkdir_tree", Drive: drive, Tree: cand, Timestamp: ts,
		}, sizeKey)
		if err == nil && len(enc) <= maxEncodedOpsLen {
			batch = cand
			continue
		}
		if len(batch) > 0 {
			batches = append(batches, batch)
			batch = []tg.OpsFolderNode{n}
		} else {
			batches = append(batches, []tg.OpsFolderNode{n})
		}
	}
	if len(batch) > 0 {
		batches = append(batches, batch)
	}
	return batches
}

func (s *Server) emitMkdirTreeAsync(drive string, nodes []tg.OpsFolderNode) {
	if s == nil || (s.postOpsEv == nil && s.postOpsEvKey == nil) || s.IsOffline() || len(nodes) == 0 {
		return
	}
	if drive == "" {
		drive = "normal"
	}
	var sizeKey []byte
	if drive == "vault" && s.vaultKeyFn != nil {
		if mk, err := s.vaultKeyFn(); err == nil && len(mk) == 32 {
			sizeKey = mk
			defer clear(sizeKey)
		}
	}
	ts := time.Now().Unix()
	for _, chunk := range ChunkMkdirTreeOps(drive, nodes, ts, sizeKey) {
		s.emitOpsRawAsync(drive, tg.OpsEvent{
			Op:        "mkdir_tree",
			Drive:     drive,
			Tree:      chunk,
			Timestamp: ts,
		}, "")
	}
}

func (s *Server) emitOpsRawAsync(drive string, ev tg.OpsEvent, nodeID string) {
	if s == nil || (s.postOpsEv == nil && s.postOpsEvKey == nil) || s.IsOffline() {
		return
	}
	if drive == "" {
		drive = "normal"
	}
	ev.Drive = drive
	var vaultMK []byte
	if drive == "vault" {
		if s.vaultKeyFn == nil {
			return
		}
		mk, err := s.vaultKeyFn()
		if err != nil || len(mk) != 32 {
			return
		}
		vaultMK = mk
	}
	go func(key []byte) {
		if len(key) > 0 {
			defer clear(key)
		}
		ctx, cancel := context.WithTimeout(s.baseCtx, 15*time.Second)
		defer cancel()
		var oldMsgID int64
		metaKey := s.opsMsgMetaKey(drive, nodeID)
		if nodeID != "" && s.normalDB != nil && s.normalDB.DB() != nil {
			var raw string
			if s.normalDB.DB().QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, metaKey).Scan(&raw) == nil {
				oldMsgID, _ = strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
			}
		}
		var newMsgID int64
		var pErr error
		if drive == "vault" && s.postOpsEvKey != nil {
			newMsgID, pErr = s.postOpsEvKey(ctx, drive, ev, key)
		} else if s.postOpsEv != nil {
			encoded, err := tg.EncodeOpsEvent(ev, key)
			if err != nil {
				return
			}
			newMsgID, pErr = s.postOpsEv(ctx, drive, encoded)
		} else {
			return
		}
		if pErr != nil || newMsgID <= 0 {
			return
		}
		if nodeID != "" && s.normalDB != nil && s.normalDB.DB() != nil {
			_, _ = s.normalDB.DB().ExecContext(ctx, `INSERT OR REPLACE INTO meta (key, value) VALUES (?, ?)`, metaKey, strconv.FormatInt(newMsgID, 10))
		}
		if oldMsgID > 0 && oldMsgID != newMsgID {
			if chID := s.loadStorageChannelID(ctx); chID > 0 {
				s.deleteTelegramBlobs(ctx, []vfs.TelegramBlobRef{{ChannelID: chID, MessageID: oldMsgID}})
			}
		}
	}(vaultMK)
}
