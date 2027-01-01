package mount

import (
	"context"
	"io"
)

// WriteHooks connects writable desktop mount operations to Telegram upload,
// cloud sync dirty-marking, and live WebSocket UI refreshes.
type WriteHooks struct {
	CommitVolume   func(ctx context.Context, kind string, r io.Reader) (blobID string, chID, topicID, msgID int64, err error)
	MarkDirty      func(drive string)
	RefreshUI      func(drive string)
	PersistVault   func(ctx context.Context)
	ReportTransfer func(payload map[string]any)
	EnqueueThumb   func(drive, nodeID string)
	DeleteMessages func(ctx context.Context, channelID int64, msgIDs []int) error
	QueueDelete    func(chID, msgID int64)
}
