package api

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestPendingTGDeletesDeadLetterAndPermanentErrorDrop(t *testing.T) {
	ctx := context.Background()
	ldb, err := vfs.OpenLocalDB(ctx, filepath.Join(t.TempDir(), "local.db"))
	if err != nil {
		t.Fatalf("OpenLocalDB: %v", err)
	}
	defer func() { _ = ldb.Close() }()
	ResetPendingDeleteBackoff()

	now := time.Now().Unix()
	// Row 1: exceeded maxPendingDeleteAttempts -> must be dropped without calling deleteMsgs.
	_, _ = ldb.DB().ExecContext(ctx, `INSERT INTO pending_tg_deletes (channel_id, message_id, created_at, attempts) VALUES (1, 101, ?, ?)`, now, maxPendingDeleteAttempts)
	// Row 2: permanent Telegram error -> must be dropped immediately.
	_, _ = ldb.DB().ExecContext(ctx, `INSERT INTO pending_tg_deletes (channel_id, message_id, created_at, attempts) VALUES (1, 102, ?, 0)`, now)

	srv := &Server{
		localDB: ldb,
		tgDeps: tgDeps{
			deleteMsgs: func(_ context.Context, _ int64, ids []int) error {
				for _, id := range ids {
					if id == 101 {
						t.Fatal("M3-H16 regression: dead-letter row should not be retried")
					}
				}
				return errors.New("RPC error 400: MESSAGE_ID_INVALID")
			},
		},
	}
	_ = srv.DrainPendingTelegramDeletes(ctx)
	var remaining int
	_ = ldb.DB().QueryRowContext(ctx, `SELECT COUNT(1) FROM pending_tg_deletes`).Scan(&remaining)
	if remaining != 0 {
		t.Fatalf("M3-H16 regression: expected dead-letter & permanent-error rows dropped, got %d remaining", remaining)
	}
}

func TestHandlePatchNodeReturns409ForTrashedNode(t *testing.T) {
	ctx := context.Background()
	ndb, err := vfs.OpenNormalDB(ctx, filepath.Join(t.TempDir(), "normal.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	now := time.Now().Unix()
	_, _ = ndb.DB().ExecContext(ctx, `INSERT INTO nodes (id, parent_id, name, node_type, is_trashed, trashed_at, created_at, updated_at) VALUES ('tr-1', 'root', 'x.txt', 'file', 1, ?, ?, ?)`, now, now, now)

	srv := &Server{normalDB: ndb}
	req := httptest.NewRequest(http.MethodPatch, "/api/v1/nodes/tr-1", bytes.NewBufferString(`{"drive":"normal","name":"y.txt"}`))
	req.SetPathValue("id", "tr-1")
	rec := httptest.NewRecorder()
	srv.handlePatchNode(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("M3-H15 regression: expected 409 ERR_NODE_TRASHED, got %d (%s)", rec.Code, rec.Body.String())
	}
}
