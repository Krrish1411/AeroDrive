package syncer

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// DeltaEntry mirrors a row in SQLite sync_deltas.
type DeltaEntry struct {
	Seq         int64  `json:"seq"`
	Op          string `json:"op"`
	TableName   string `json:"table_name"`
	RowID       string `json:"row_id"`
	PayloadJSON string `json:"payload_json"`
	Rev         int64  `json:"rev,omitempty"`
	DeviceID    string `json:"device_id,omitempty"`
	CreatedAt   int64  `json:"created_at"`
	Uploaded    bool   `json:"uploaded"`
}

// SyncCaption is the parsed metadata carried in #Normal-VFS-Backups / #Vault-VFS-Backups message captions.
type SyncCaption struct {
	Drive     string
	Kind      string // "delta" or "snap"
	RevID     int64
	ParentRev int64
	DeviceID  string
}

// AppendDelta records a single VFS mutation into sync_deltas.
func AppendDelta(ctx context.Context, db *sql.DB, op, tableName, rowID, payloadJSON string) error {
	_, err := db.ExecContext(ctx, `
INSERT INTO sync_deltas (op, table_name, row_id, payload_json, created_at, uploaded)
VALUES (?, ?, ?, ?, ?, 0)`,
		op, tableName, rowID, payloadJSON, time.Now().Unix())
	if err != nil {
		return fmt.Errorf("syncer.appendDelta: %w", err)
	}
	return nil
}

// ListPendingDeltas returns all unuploaded delta rows ordered by seq ascending.
func ListPendingDeltas(ctx context.Context, db *sql.DB) ([]DeltaEntry, error) {
	rows, err := db.QueryContext(ctx, `
SELECT seq, op, table_name, row_id, payload_json, created_at, uploaded
FROM sync_deltas WHERE uploaded = 0 ORDER BY seq ASC`)
	if err != nil {
		return nil, fmt.Errorf("syncer.listPending: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]DeltaEntry, 0)
	for rows.Next() {
		var d DeltaEntry
		var up int64
		if err := rows.Scan(&d.Seq, &d.Op, &d.TableName, &d.RowID, &d.PayloadJSON, &d.CreatedAt, &up); err != nil {
			return nil, fmt.Errorf("syncer.listPending: scan: %w", err)
		}
		d.Uploaded = up != 0
		out = append(out, d)
	}
	return out, rows.Err()
}

// MarkDeltasUploaded marks all deltas up to maxSeq as synced to Telegram.
func MarkDeltasUploaded(ctx context.Context, db *sql.DB, maxSeq int64) error {
	if _, err := db.ExecContext(ctx, `UPDATE sync_deltas SET uploaded = 1 WHERE seq <= ? AND uploaded = 0`, maxSeq); err != nil {
		return fmt.Errorf("syncer.markUploaded: %w", err)
	}
	return nil
}

// FormatSyncCaption builds AD_SYNC|v2|<drive>|<kind>|<rev_id>|<parent_rev>|<device_id>.
func FormatSyncCaption(drive, kind string, revID, parentRev int64, deviceID string) string {
	return fmt.Sprintf("AD_SYNC|v2|%s|%s|%d|%d|%s", drive, kind, revID, parentRev, deviceID)
}

// ParseSyncCaption parses an AD_SYNC|v2|... caption string.
func ParseSyncCaption(caption string) (SyncCaption, bool) {
	parts := strings.Split(strings.TrimSpace(caption), "|")
	if len(parts) != 7 || parts[0] != "AD_SYNC" || parts[1] != "v2" {
		return SyncCaption{}, false
	}
	revID, err1 := strconv.ParseInt(parts[4], 10, 64)
	parentRev, err2 := strconv.ParseInt(parts[5], 10, 64)
	if err1 != nil || err2 != nil {
		return SyncCaption{}, false
	}
	return SyncCaption{
		Drive:     parts[2],
		Kind:      parts[3],
		RevID:     revID,
		ParentRev: parentRev,
		DeviceID:  parts[6],
	}, true
}
