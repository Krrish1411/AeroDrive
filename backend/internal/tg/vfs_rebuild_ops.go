package tg

import (
	"context"
	"fmt"
	"log"
	"strings"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func scanRebuildOpsEvents(
	runCtx context.Context,
	client *telegram.Client,
	peer *tg.InputPeerChannel,
	topicVFS int64,
	drive string,
	vaultMK []byte,
) ([]vfs.RebuiltOp, error) {
	var rebuiltOps []vfs.RebuiltOp
	opsOffset := 0
	batchSeen := make(map[string]map[int]struct{})
	batchTotal := make(map[string]int)
	for page := 0; page < rebuildMaxPages && runCtx.Err() == nil; page++ {
		var replies tg.MessagesMessagesClass
		rErr := withFloodWaitRetry(runCtx, func() error {
			var e error
			replies, e = client.API().MessagesGetReplies(runCtx, &tg.MessagesGetRepliesRequest{
				Peer:     peer,
				MsgID:    int(topicVFS),
				OffsetID: opsOffset,
				Limit:    rebuildPageSize,
			})
			return e
		})
		if rErr != nil {
			return nil, fmt.Errorf("scan ops page %d: %w", page, rErr)
		}
		msgs := extractTGMessageClasses(replies)
		if len(msgs) == 0 {
			break
		}
		minID := 0
		for _, mc := range msgs {
			m, ok := mc.(*tg.Message)
			if !ok {
				continue
			}
			if minID == 0 || m.ID < minID {
				minID = m.ID
			}
			if m.Media != nil || strings.TrimSpace(m.Message) == "" {
				continue
			}
			ev, found, dErr := DecodeOpsEvent(m.Message, vaultMK)
			if found && dErr == nil && ev.Drive == drive {
				if ev.Op == "mkdir_tree" && len(ev.Tree) > 0 {
					if ev.BatchTot > 1 {
						bKey := fmt.Sprintf("%d:%d", ev.Timestamp, ev.BatchTot)
						if batchSeen[bKey] == nil {
							batchSeen[bKey] = make(map[int]struct{})
						}
						batchSeen[bKey][ev.BatchIdx] = struct{}{}
						batchTotal[bKey] = ev.BatchTot
					}
					for _, fn := range ev.Tree {
						rebuiltOps = append(rebuiltOps, vfs.RebuiltOp{
							Op:          "mkdir",
							NodeID:      fn.ID,
							NewName:     fn.Name,
							NewParentID: fn.ParentID,
							Timestamp:   ev.Timestamp,
							MsgID:       int64(m.ID),
						})
					}
				} else {
					rebuiltOps = append(rebuiltOps, vfs.RebuiltOp{
						Op:          ev.Op,
						NodeID:      ev.NodeID,
						NewName:     ev.NewName,
						NewParentID: ev.NewParentID,
						Timestamp:   ev.Timestamp,
						MsgID:       int64(m.ID),
					})
				}
			}
		}
		if len(msgs) < rebuildPageSize || minID == 0 || minID == opsOffset {
			break
		}
		opsOffset = minID
	}
	for bKey, tot := range batchTotal {
		if len(batchSeen[bKey]) < tot {
			log.Printf("aerodrive: tg.rebuild (%s): incomplete mkdir_tree batch %s (%d/%d chunks)", drive, bKey, len(batchSeen[bKey]), tot)
		}
	}
	return rebuiltOps, nil
}
