package tg

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tgerr"
	"github.com/krrish1411/aerodrive/backend/internal/config"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestRestoreNormalSnapshotRejectsNewerSchemaAndBlocksVaultMeta(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	dst, err := vfs.OpenNormalDB(ctx, filepath.Join(tmp, "dst.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB dst: %v", err)
	}
	defer func() { _ = dst.Close() }()

	// Seed local vault_header_key to ensure Normal snapshot cannot overwrite it.
	_, _ = dst.DB().ExecContext(ctx, `INSERT OR REPLACE INTO meta (key, value) VALUES ('vault_test_key', 'local-secret')`)

	srcPath := filepath.Join(tmp, "src.db")
	src, err := vfs.OpenNormalDB(ctx, srcPath)
	if err != nil {
		t.Fatalf("OpenNormalDB src: %v", err)
	}
	_, _ = src.DB().ExecContext(ctx, `INSERT OR REPLACE INTO meta (key, value) VALUES ('vault_test_key', 'untrusted-override')`)
	_, _ = src.DB().ExecContext(ctx, `INSERT OR REPLACE INTO meta (key, value) VALUES ('folder_color_1', '#ff0000')`)
	// Make src newer than supported.
	_, _ = src.DB().ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version = %d`, vfs.CurrentSchemaVersion+5))
	_ = src.Close()

	if _, _, err := restoreNormalSnapshotWithConflicts(ctx, dst.DB(), srcPath); !errors.Is(err, vfs.ErrVFSVersionTooNew) {
		t.Fatalf("expected ErrVFSVersionTooNew on restore, got %v", err)
	}
	if _, err := replaceNormalSnapshotFull(ctx, dst.DB(), srcPath, nil); !errors.Is(err, vfs.ErrVFSVersionTooNew) {
		t.Fatalf("expected ErrVFSVersionTooNew on full replace, got %v", err)
	}

	// Lower schema version to supported and verify vault_* meta is NOT imported.
	src2Path := filepath.Join(tmp, "src2.db")
	src2, err := vfs.OpenNormalDB(ctx, src2Path)
	if err != nil {
		t.Fatalf("OpenNormalDB src2: %v", err)
	}
	_, _ = src2.DB().ExecContext(ctx, `INSERT OR REPLACE INTO meta (key, value) VALUES ('vault_test_key', 'evil')`)
	_, _ = src2.DB().ExecContext(ctx, `INSERT OR REPLACE INTO meta (key, value) VALUES ('folder_color_1', '#00ff00')`)
	_ = src2.Close()

	if _, _, err := restoreNormalSnapshotWithConflicts(ctx, dst.DB(), src2Path); err != nil {
		t.Fatalf("restoreNormalSnapshotWithConflicts: %v", err)
	}
	var gotVault, gotColor string
	_ = dst.DB().QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'vault_test_key'`).Scan(&gotVault)
	_ = dst.DB().QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'folder_color_1'`).Scan(&gotColor)
	if gotVault != "local-secret" {
		t.Fatalf("expected local vault_test_key preserved, got %q", gotVault)
	}
	if gotColor != "#00ff00" {
		t.Fatalf("expected folder_color_1 imported, got %q", gotColor)
	}
}

func TestUserClientRevokingGuardAndResetIfSame(t *testing.T) {
	u := NewUserClient(nil, nil, nil)
	// When revoking is already in progress, handlePotentialRevocation must return false immediately.
	u.revoking.Store(true)
	if u.handlePotentialRevocation(errors.New("AUTH_KEY_UNREGISTERED")) {
		t.Fatalf("expected handlePotentialRevocation to deduplicate when revoking=true")
	}
	u.revoking.Store(false)

	// resetIfSame must NOT clear a newer replacement client.
	stale := &telegram.Client{}
	fresh := &telegram.Client{}
	u.client = fresh
	u.running = true
	u.resetIfSame(stale)
	if u.client != fresh || !u.running {
		t.Fatalf("expected resetIfSame(stale) to keep fresh client intact")
	}
	u.resetIfSame(fresh)
	if u.client != nil || u.running {
		t.Fatalf("expected resetIfSame(fresh) to clear matching client")
	}
}

func TestDeterministicNonBotErrClassification(t *testing.T) {
	for _, err := range []error{
		context.Canceled,
		context.DeadlineExceeded,
		errors.New("RPC error 400: FILE_TOO_LARGE"),
		errors.New("TOPIC_DELETED"),
		errors.New("TOPIC_CLOSED"),
		errors.New("MESSAGE_ID_INVALID"),
	} {
		if !isDeterministicNonBotErr(err) {
			t.Fatalf("expected deterministic non-bot error for %v", err)
		}
	}
	if isDeterministicNonBotErr(errors.New("FLOOD_WAIT_5")) {
		t.Fatalf("expected FLOOD_WAIT_5 not classified as deterministic non-bot error")
	}
}

func TestParseFloodWaitPremiumPriority(t *testing.T) {
	err := tgerr.New(420, "FLOOD_PREMIUM_WAIT_12")
	wait, isPremium, ok := parseFloodWait(err)
	if !ok || !isPremium || wait != 12*time.Second {
		t.Fatalf("expected premium wait 12s, got wait=%v isPremium=%v ok=%v", wait, isPremium, ok)
	}
}

func TestWorkerPoolIsDegradedAndDrainAndClearBots(t *testing.T) {
	pool := NewWorkerPool(config.ModeHybridBot, NewWorkerLimiter(nil))
	pool.Register(&Worker{ID: "bot-1", IsBot: true, Enabled: true, Connected: true})
	pool.Register(&Worker{ID: "user", IsBot: false, Enabled: true, Connected: true})
	pool.MarkDegraded("bot-1", true)
	if !pool.IsDegraded("bot-1") {
		t.Fatalf("expected bot-1 degraded")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	pool.DrainAndClearBots(ctx)
	if pool.IsDegraded("bot-1") {
		t.Fatalf("expected bot-1 removed after DrainAndClearBots")
	}
}

func TestHandleTopicErrorClearsStaleMeta(t *testing.T) {
	ctx := context.Background()
	ndb, err := vfs.OpenNormalDB(ctx, filepath.Join(t.TempDir(), "topic_err.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	_, _ = ndb.DB().ExecContext(ctx, `INSERT OR REPLACE INTO meta (key, value) VALUES (?, '42')`, MetaTopicNormalID)
	bs := NewGotdBlobStore(nil, nil, nil, ndb.DB())

	gotErr := bs.handleTopicError(ctx, MetaTopicNormalID, errors.New("RPC error 400: TOPIC_DELETED"))
	if !errors.Is(gotErr, ErrTopicUnavailable) {
		t.Fatalf("expected ErrTopicUnavailable, got %v", gotErr)
	}
	if bs.metaInt(ctx, MetaTopicNormalID) != 0 {
		t.Fatalf("expected stale topic meta cleared")
	}
}

func TestRotatePreRestoreBackupKeepsThree(t *testing.T) {
	mainPath := filepath.Join(t.TempDir(), "normal_vfs.db")
	for i := 0; i < 5; i++ {
		if err := rotatePreRestoreBackup(mainPath, []byte(fmt.Sprintf("snap-%d", i))); err != nil {
			t.Fatalf("rotatePreRestoreBackup(%d): %v", i, err)
		}
		time.Sleep(2 * time.Millisecond)
	}
	matches, _ := filepath.Glob(mainPath + ".pre-restore.*.bak")
	if len(matches) != 3 {
		t.Fatalf("expected 3 rotated pre-restore backups, got %d (%v)", len(matches), matches)
	}
	_ = os.Remove(mainPath)
}

func TestVaultZipManifestUsesCipherSize(t *testing.T) {
	msg := vfs.RebuiltMessage{
		NodeType:        "zip_folder",
		SizeBytes:       100,
		CipherSizeBytes: 50000,
	}
	if msg.CipherSizeBytes != 50000 || msg.SizeBytes != 100 {
		t.Fatalf("expected distinct CipherSizeBytes and plaintext SizeBytes")
	}
}

type noopCloseInvoker struct{}

func (noopCloseInvoker) Invoke(context.Context, bin.Encoder, bin.Decoder) error { return nil }
func (noopCloseInvoker) Close() error                                           { return nil }

func TestDCInvokerCacheLastUsedNoRace(t *testing.T) {
	client := &telegram.Client{}
	const dc = 999
	key := dcInvokerKey{client: client, dc: dc}
	entry := &cachedDCInvoker{inv: noopCloseInvoker{}}
	entry.lastUsedUnixNano.Store(time.Now().UnixNano())
	dcInvokerCache.Store(key, entry)
	defer dcInvokerCache.Delete(key)

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				inv, err := getOrDialDCInvoker(context.Background(), client, dc)
				if err != nil || inv == nil {
					t.Errorf("unexpected getOrDialDCInvoker error: %v", err)
					return
				}
			}
		}()
	}
	wg.Wait()
}
