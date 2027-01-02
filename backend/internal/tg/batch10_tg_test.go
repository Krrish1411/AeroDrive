package tg

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/secrets"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

func TestIsPermanentBotErrExtended(t *testing.T) {
	for _, msg := range []string{
		"TOKEN_INVALID",
		"TOKEN_REVOKED",
		"ACCESS_TOKEN_EXPIRED",
		"USER_DEACTIVATED_BAN",
		"CHAT_WRITE_FORBIDDEN",
		"CHANNEL_INVALID",
		"AUTH_KEY_UNREGISTERED",
	} {
		if !isPermanentBotErr(errors.New(msg)) {
			t.Fatalf("M3-H08: expected %q classified as permanent bot error", msg)
		}
	}
	if isPermanentBotErr(errors.New("FLOOD_WAIT_3")) {
		t.Fatal("FLOOD_WAIT_3 must not be permanent")
	}
}

func TestCommitVolumeAndSnapshotRejectZeroTopic(t *testing.T) {
	ctx := context.Background()
	ndb, err := vfs.OpenNormalDB(ctx, filepath.Join(t.TempDir(), "b10_topic.db"))
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	store := secrets.NewStore(t.TempDir())
	_ = store.Seal(secrets.SecretsPayload{APIID: 12345, APIHash: "0123456789abcdef0123456789abcdef", UserSessionBlob: []byte{1}})
	_, _ = ndb.DB().ExecContext(ctx, `INSERT OR REPLACE INTO meta (key, value) VALUES (?, '1001')`, MetaStorageChannelID)

	bs := NewGotdBlobStore(store, &sync.Mutex{}, nil, ndb.DB())
	if _, _, _, _, err := bs.CommitVolume(ctx, "individual", bytes.NewReader([]byte("hi"))); err == nil {
		t.Fatal("M3-H09: CommitVolume must fail closed when topicID == 0")
	}
	if err := bs.UploadSnapshot(ctx, MetaTopicNormalVFSID, "snap.zst", "cap", bytes.NewReader([]byte("hi"))); err == nil {
		t.Fatal("M3-H09: UploadSnapshot must fail closed when topicID == 0")
	}
}

func TestCommitQueueReclaimsSlotOnCancel(t *testing.T) {
	q := NewCommitQueue(5 * time.Second)
	if err := q.Acquire(context.Background()); err != nil {
		t.Fatalf("first Acquire: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()
	if err := q.Acquire(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	q.mu.Lock()
	remaining := time.Until(q.nextAt)
	q.mu.Unlock()
	if remaining > 6*time.Second {
		t.Fatalf("M2-L10: cancelled waiter burned an extra slot (remaining=%v)", remaining)
	}
}

type mockAuthBackend struct {
	mu      sync.Mutex
	exports int
}

func (m *mockAuthBackend) SendCode(context.Context, int, string, string) (string, error) {
	return "pch", nil
}
func (m *mockAuthBackend) SignIn(context.Context, string, string, string) (AuthUser, string, error) {
	return AuthUser{ID: 1}, "", nil
}
func (m *mockAuthBackend) CheckPassword(context.Context, string) (AuthUser, error) {
	return AuthUser{ID: 1}, nil
}
func (m *mockAuthBackend) ExportQRToken(context.Context, int, string) ([]byte, int64, error) {
	m.mu.Lock()
	m.exports++
	m.mu.Unlock()
	return []byte("tok"), time.Now().Add(time.Minute).Unix(), nil
}

func TestQRLoginAndAuthManagerGuards(t *testing.T) {
	store := secrets.NewStore(t.TempDir())
	backend := &mockAuthBackend{}
	auth := NewAuthManager(store, &sync.Mutex{}, backend)
	if err := auth.SaveCredentials(12345, "0123456789abcdef0123456789abcdef"); err != nil {
		t.Fatalf("SaveCredentials: %v", err)
	}
	// M-M22: full-hash comparison catches middle-char differences even when last 4 match.
	if !auth.CredentialsDiffer(12345, "ffffffffffffffffffffffffffffcdef") {
		t.Fatal("M-M22: CredentialsDiffer must detect mismatch outside last 4 chars")
	}
	if auth.CredentialsDiffer(12345, "0123456789abcdef0123456789abcdef") {
		t.Fatal("M-M22: identical credentials must return false")
	}
	// M2-H14: CompleteQRAuthWithGen/RequireQR2FAWithGen reject stale gen.
	staleGen := auth.AuthGen()
	auth.bumpAuthGen()
	if auth.CompleteQRAuthWithGen(staleGen) || auth.RequireQR2FAWithGen("", staleGen) {
		t.Fatal("M2-H14: stale authGen must be rejected")
	}
	// M2-H12: QR Cancel bumps qrGen.
	qr := NewQRLoginManager(auth, nil)
	before := qr.qrGen.Load()
	qr.Cancel()
	if qr.qrGen.Load() <= before {
		t.Fatal("M2-H12: Cancel must increment qrGen")
	}
}

func TestCheckBotInChannelRejectsEmptyAndNonAdmin(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true,"result":{"status":"member"}}`))
	}))
	defer ts.Close()
	p := &HTTPBotProvisioner{BaseURL: ts.URL, Client: ts.Client()}
	if err := p.CheckBotInChannel(context.Background(), "", 1001); err == nil {
		t.Fatal("M2-M15: empty token must fail CheckBotInChannel")
	}
	if err := p.CheckBotInChannel(context.Background(), "12345:abcdefghij", 1001); err == nil {
		t.Fatal("M2-M15: non-admin 'member' must fail CheckBotInChannel")
	}
}

func TestPurgeRefCachesForWorkerAndDCMigrateMutex(t *testing.T) {
	PurgeRefCaches()
	CacheChannelAccessHashForWorker("bot-a", 1001, 55)
	CacheChannelAccessHashForWorker("bot-b", 1001, 66)
	PurgeRefCachesForWorker("bot-a")
	if _, ok := channelHashCache.Load(channelHashCacheKey("bot-a", 1001)); ok {
		t.Fatal("M-M11: expected bot-a evicted")
	}
	if _, ok := channelHashCache.Load(channelHashCacheKey("bot-b", 1001)); !ok {
		t.Fatal("M-M11: expected bot-b preserved")
	}
	if dcMigrateMutex(2) == dcMigrateMutex(4) {
		t.Fatal("M-H18: distinct DCs must not share the same mutex")
	}
	if maxDeleteBatchSize > 100 {
		t.Fatalf("M-H07: maxDeleteBatchSize=%d exceeds 100", maxDeleteBatchSize)
	}
	PurgeRefCaches()
}

func TestSetMetaBatchAtomicRollback(t *testing.T) {
	dir := t.TempDir()
	dbPath := dir + "/normal.db"
	ndb, err := vfs.OpenNormalDB(t.Context(), dbPath)
	if err != nil {
		t.Fatalf("OpenNormalDB: %v", err)
	}
	defer func() { _ = ndb.Close() }()
	meta := NewSQLMetaStore(ndb.DB())
	if err := meta.SetMetaBatch(t.Context(), map[string]string{"k1": "v1", "k2": "v2"}); err != nil {
		t.Fatalf("SetMetaBatch commit failed: %v", err)
	}
	v1, ok1, err := meta.GetMeta(t.Context(), "k1")
	if err != nil || !ok1 || v1 != "v1" {
		t.Fatalf("expected k1=v1, got %q ok=%v err=%v", v1, ok1, err)
	}
	// Force atomic rollback via CHECK constraint trigger on bad key.
	_, _ = ndb.DB().Exec(`CREATE TRIGGER deny_bad BEFORE INSERT ON meta WHEN NEW.key = 'bad' BEGIN SELECT RAISE(ABORT, 'boom'); END;`)
	if err := meta.SetMetaBatch(t.Context(), map[string]string{"good_after": "should_rollback", "bad": "fail"}); err == nil {
		t.Fatal("M2-H13: expected SetMetaBatch error on trigger abort")
	}
	if _, ok, _ := meta.GetMeta(t.Context(), "good_after"); ok {
		t.Fatal("M2-H13: SetMetaBatch did not roll back atomically")
	}
}

func TestPromoteBotAdminColdRestartGetMeFallback(t *testing.T) {
	var hits int
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		_, _ = w.Write([]byte(`{"ok":true,"result":{"id":77777,"is_bot":true,"username":"cold_restart_bot"}}`))
	}))
	defer ts.Close()
	p := &HTTPBotProvisioner{
		BaseURL:          ts.URL,
		Client:           ts.Client(),
		UserClient:       &UserClient{},
		StorageChannelID: func(context.Context) int64 { return 1001 },
		LookupBotToken: func(id int64) (string, bool) {
			if id == 77777 {
				return "77777:abcdefghijklmno", true
			}
			return "", false
		},
	}
	// Fails later on unstarted UserClient.Run, NOT on missing username.
	err := p.PromoteBotAdmin(context.Background(), 77777, BotAdminRights{PostMessages: true})
	if hits != 1 {
		t.Fatalf("M2-H15: expected getMe fallback hit=1, got %d (err=%v)", hits, err)
	}
	p.mu.Lock()
	gotUser := p.botUsernames[77777]
	p.mu.Unlock()
	if gotUser != "cold_restart_bot" {
		t.Fatalf("M2-H15: expected cached username cold_restart_bot, got %q", gotUser)
	}
}
