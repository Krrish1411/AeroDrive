package api

import (
	"context"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func (s *Server) commitMultiPartUpload(
	ctx context.Context,
	req multiPartUploadReq,
	primaryNodeID string,
	partGrpID string,
	blobKind string,
	isEnc int,
	cumDone int64,
	uploaded []uploadedPartInfo,
	rollback func(),
) (string, error) {
	tx, err := req.db.BeginTx(ctx, nil)
	if err != nil {
		rollback()
		return "", err
	}
	defer func() { _ = tx.Rollback() }()

	fileName := req.fileName
	if uName, uErr := vfs.UniqueChildNameTx(ctx, tx, req.parentID, fileName, false); uErr == nil {
		fileName = uName
	}
	now := time.Now().Unix()
	for _, p := range uploaded {
		var hashVal any
		if req.drive != "vault" && p.hashHex != "" {
			hashVal = p.hashHex
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO blobs (id, kind, channel_id, topic_id, message_id, size_bytes, blake3_hash, ref_count, dead_bytes, is_encrypted, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, 1, 0, ?, ?)`,
			p.blobID, blobKind, p.chatID, p.topicID, p.msgID, p.plainBytes, hashVal, isEnc, now); err != nil {
			rollback()
			return "", err
		}
	}
	p0 := uploaded[0]
	thumbSize := len(req.thumbWebP)
	if _, err := tx.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, zip_comp_size, part_index, part_group_id, thumb_size, is_trashed, created_at, updated_at)
VALUES (?, ?, ?, 'file', ?, ?, ?, ?, ?, 0, ?, ?, 0, ?, ?)`,
		primaryNodeID, req.parentID, fileName, req.mimeType, req.cat, cumDone, p0.blobID, p0.plainBytes, partGrpID, thumbSize, now, now); err != nil {
		rollback()
		return "", err
	}
	for _, p := range uploaded[1:] {
		if _, err := tx.ExecContext(ctx, `
INSERT INTO nodes (id, parent_id, name, node_type, mime_type, category, size_bytes, blob_id, part_index, part_group_id, is_trashed, created_at, updated_at)
VALUES (?, ?, ?, 'file_part', ?, ?, ?, ?, ?, ?, 0, ?, ?)`,
			p.nodeID, req.parentID, fileName, req.mimeType, req.cat, p.plainBytes, p.blobID, p.partIdx, partGrpID, now, now); err != nil {
			rollback()
			return "", err
		}
	}
	if req.drive == "vault" {
		defer clear(req.thumbWebP)
		if s.vaultHolder == nil || !s.vaultHolder.IsUnlocked() || s.VaultEpoch() != req.startVaultEpoch {
			rollback()
			return "", crypto.ErrVaultLocked
		}
	}
	if err := tx.Commit(); err != nil {
		rollback()
		return "", err
	}

	vaultOK := req.drive != "vault" || (s.vaultHolder != nil && s.vaultHolder.IsUnlocked() && (req.startVaultEpoch == 0 || s.VaultEpoch() == req.startVaultEpoch))
	if len(req.thumbWebP) > 0 && vaultOK {
		if s.thumbCache != nil {
			s.thumbCache.Put(req.drive, primaryNodeID, append([]byte(nil), req.thumbWebP...))
		}
		if s.thumbSync != nil {
			cp := append([]byte(nil), req.thumbWebP...)
			startEp := req.startVaultEpoch
			go func() {
				if req.drive == "vault" && (s.vaultHolder == nil || !s.vaultHolder.IsUnlocked() || (startEp > 0 && s.VaultEpoch() != startEp)) {
					clear(cp)
					return
				}
				s.thumbSync(s.baseCtx, req.drive, primaryNodeID, cp)
			}()
		}
	}
	if req.drive == "vault" {
		if err := s.persistVaultIfUnlocked(ctx); err != nil {
			return "", err
		}
	}
	s.markDriveDirty(req.drive)
	s.hub.Broadcast("drive.refresh", map[string]any{"drive": req.drive})
	if req.jobID != "" {
		s.hub.Broadcast("transfer.progress", map[string]any{
			"job_id": req.jobID, "name": fileName, "drive": req.drive, "direction": "upload",
			"bytes_done": cumDone, "bytes_total": cumDone,
			"parts_done": len(uploaded), "parts_total": len(uploaded),
			"phase": "completed", "status": "completed",
		})
	}
	return primaryNodeID, nil
}
