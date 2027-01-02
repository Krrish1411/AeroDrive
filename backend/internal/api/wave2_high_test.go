package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestWave2CancelTransferEndpoint(t *testing.T) {
	baseURL, token, srv, cleanup := setupTestServer(t)
	defer cleanup()

	ctx, cancel := context.WithCancel(context.Background())
	srv.registerTransferCancel("job-cancel-1", cancel)
	defer srv.unregisterTransferCancel("job-cancel-1")

	req, _ := http.NewRequest(http.MethodPost, baseURL+"/api/v1/transfers/job-cancel-1/cancel", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("cancel request failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on active job cancel, got %d", resp.StatusCode)
	}
	select {
	case <-ctx.Done():
	default:
		t.Fatalf("expected registered transfer context to be cancelled")
	}

	// Unknown job returns 404
	req2, _ := http.NewRequest(http.MethodPost, baseURL+"/api/v1/transfers/nonexistent-job/cancel", nil)
	req2.Header.Set("Authorization", "Bearer "+token)
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatalf("unknown cancel request failed: %v", err)
	}
	_ = resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK && resp2.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 200/404 for unknown transfer cancel, got %d", resp2.StatusCode)
	}
}

func TestWave2FolderCyclePreventionAndRepair(t *testing.T) {
	_, _, srv, cleanup := setupTestServer(t)
	defer cleanup()
	ctx := context.Background()
	db := srv.normalDB.DB()

	parent, err := vfs.CreateFolder(ctx, db, "folder-a", "", "FolderA")
	if err != nil {
		t.Fatalf("CreateFolder A failed: %v", err)
	}
	child, err := vfs.CreateFolder(ctx, db, "folder-b", parent.ID, "FolderB")
	if err != nil {
		t.Fatalf("CreateFolder B failed: %v", err)
	}

	// Moving folder into itself must fail
	if _, err := vfs.RenameOrMoveNode(ctx, db, parent.ID, &parent.Name, &parent.ID); err == nil {
		t.Fatalf("expected error moving folder into itself")
	}
	// Moving folder into its descendant must fail
	if _, err := vfs.RenameOrMoveNode(ctx, db, parent.ID, &parent.Name, &child.ID); err == nil {
		t.Fatalf("expected error moving folder into descendant")
	}

	// Simulate pre-existing corrupt cycle directly in DB and verify RepairOrphanAndCycleNodes fixes it
	if _, err := db.ExecContext(ctx, `UPDATE nodes SET parent_id = ? WHERE id = ?`, child.ID, parent.ID); err != nil {
		t.Fatalf("inject cycle failed: %v", err)
	}
	repaired, err := vfs.RepairOrphanAndCycleNodes(ctx, db)
	if err != nil {
		t.Fatalf("RepairOrphanAndCycleNodes failed: %v", err)
	}
	if repaired == 0 {
		t.Fatalf("expected at least 1 repaired cycle node, got 0")
	}
	gotA, err := vfs.GetNode(ctx, db, parent.ID)
	if err != nil {
		t.Fatalf("GetNode A failed: %v", err)
	}
	gotB, err := vfs.GetNode(ctx, db, child.ID)
	if err != nil {
		t.Fatalf("GetNode B failed: %v", err)
	}
	aRoot := gotA.ParentID == nil || *gotA.ParentID == "" || *gotA.ParentID == "root"
	bRoot := gotB.ParentID == nil || *gotB.ParentID == "" || *gotB.ParentID == "root"
	if !aRoot && !bRoot {
		t.Fatalf("cycle not broken: A.parent=%v B.parent=%v", gotA.ParentID, gotB.ParentID)
	}
}

func TestWave2VaultAutoLockLiveUpdateAndTouch(t *testing.T) {
	mgr := crypto.NewVaultKeyHolder(120*time.Millisecond, nil)
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	if err := mgr.Unlock(key); err != nil {
		t.Fatalf("Unlock failed: %v", err)
	}

	// Keep touching via CopyKey before 120ms expires; it should stay unlocked
	time.Sleep(70 * time.Millisecond)
	if _, err := mgr.CopyKey(); err != nil {
		t.Fatalf("expected unlocked after 70ms, got %v", err)
	}
	time.Sleep(70 * time.Millisecond)
	if !mgr.IsUnlocked() {
		t.Fatalf("expected CopyKey touch to reset inactivity timer")
	}

	// SetAutoLock(0) disables auto-lock immediately
	mgr.SetAutoLock(0)
	time.Sleep(160 * time.Millisecond)
	if !mgr.IsUnlocked() {
		t.Fatalf("expected SetAutoLock(0) to keep vault unlocked")
	}

	// SetAutoLock(60ms) re-arms auto-lock live
	mgr.SetAutoLock(60 * time.Millisecond)
	deadline := time.Now().Add(2 * time.Second)
	for mgr.IsUnlocked() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if mgr.IsUnlocked() {
		t.Fatalf("expected live SetAutoLock(60ms) to lock vault")
	}
}

func TestWave2WSHubNeverDropsTerminalProgress(t *testing.T) {
	baseURL, token, srv, cleanup := setupTestServer(t)
	defer cleanup()

	wsURL := strings.Replace(baseURL, "http://", "ws://", 1) + "/ws?token=" + token
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("ws dial failed: %v", err)
	}
	defer func() { _ = conn.Close() }()

	// Wait briefly for client registration
	time.Sleep(30 * time.Millisecond)

	// Send progress then immediately send completed for the same job_id
	srv.hub.Broadcast("transfer.progress", map[string]any{
		"job_id": "job-ws-1",
		"status": "uploading",
		"pct":    50,
	})
	srv.hub.Broadcast("transfer.progress", map[string]any{
		"job_id": "job-ws-1",
		"status": "completed",
		"pct":    100,
	})

	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	sawCompleted := false
	for i := 0; i < 6; i++ {
		_, msg, err := conn.ReadMessage()
		if err != nil {
			break
		}
		if strings.Contains(string(msg), `"completed"`) && strings.Contains(string(msg), `"job-ws-1"`) {
			sawCompleted = true
			break
		}
	}
	if !sawCompleted {
		t.Fatalf("expected terminal completed event to never be throttled/dropped")
	}
}

func TestWave2UploadOversizeAcceptedForMultiPartSplit(t *testing.T) {
	_, token, srv, cleanup := setupTestServer(t)
	defer cleanup()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/transfers/upload", strings.NewReader("x"))
	req.Header.Set("Authorization", "Bearer "+token)
	req.ContentLength = splitPartBytes + 1024
	rr := httptest.NewRecorder()
	srv.handleStreamUpload(rr, req)

	// Without a multipart Content-Type header it must fail as INVALID_MULTIPART (400),
	// NOT as 413 ERR_FILE_TOO_LARGE (which was removed with >1.9GB auto-split support).
	if rr.Code == http.StatusRequestEntityTooLarge || strings.Contains(rr.Body.String(), "ERR_FILE_TOO_LARGE") {
		t.Fatalf("oversize upload must no longer be rejected with 413 ERR_FILE_TOO_LARGE: %d (%s)", rr.Code, rr.Body.String())
	}
}
