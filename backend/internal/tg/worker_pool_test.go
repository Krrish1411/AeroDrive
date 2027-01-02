package tg

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/config"
	"github.com/krrish1411/aerodrive/backend/internal/secrets"
)

type fakeBotProvisioner struct {
	failValidate bool
	lastRights   BotAdminRights
	seq          int64
}

func (f *fakeBotProvisioner) ValidateBotToken(_ context.Context, _ string) (int64, string, error) {
	if f.failValidate {
		return 0, "", errors.New("ACCESS_TOKEN_INVALID")
	}
	f.seq++
	return 888000 + f.seq, fmt.Sprintf("aero_worker_bot_%d", f.seq), nil
}

func (f *fakeBotProvisioner) PromoteBotAdmin(_ context.Context, _ int64, rights BotAdminRights) error {
	f.lastRights = rights
	return nil
}

func TestWorkerPoolRoutingFloodSkipAndFallback(t *testing.T) {
	lim := NewWorkerLimiter(nil)
	pool := NewWorkerPool(config.ModeHybridBot, lim)

	user := &Worker{ID: "user", IsBot: false, Enabled: true, Connected: true}
	b1 := &Worker{ID: "bot-1", IsBot: true, Enabled: true, Connected: true}
	b2 := &Worker{ID: "bot-2", IsBot: true, Enabled: true, Connected: true}

	pool.Register(user)
	pool.Register(b1)
	pool.Register(b2)

	// Flood bot-1 -> must pick bot-2.
	lim.ReportFloodWait("bot-1", errors.New("FLOOD_WAIT_10"))
	w, rel, err := pool.PickUploadWorker()
	if err != nil || w.ID != "bot-2" {
		t.Fatalf("expected bot-2 when bot-1 flooded, got %+v err=%v", w, err)
	}
	rel()

	// Degrade bot-2 -> fallback to user worker.
	pool.MarkDegraded("bot-2", true)
	w, rel, err = pool.PickDownloadWorker()
	if err != nil || w.ID != "user" {
		t.Fatalf("expected user fallback, got %+v err=%v", w, err)
	}
	rel()

	// SingleUser mode always selects user worker even with healthy bot.
	pool.MarkDegraded("bot-2", false)
	pool.SetMode(config.ModeSingleUser)
	w, rel, err = pool.PickUploadWorker()
	if err != nil || w.ID != "user" {
		t.Fatalf("expected user in single_user mode, got %+v err=%v", w, err)
	}
	rel()
}

func TestWorkerPoolGracefulDrainRemove(t *testing.T) {
	pool := NewWorkerPool(config.ModeHybridBot, nil)
	b1 := &Worker{ID: "bot-1", IsBot: true, Enabled: true, Connected: true}
	pool.Register(b1)

	_, rel, err := pool.PickUploadWorker()
	if err != nil {
		t.Fatalf("PickUploadWorker failed: %v", err)
	}
	go func() {
		time.Sleep(30 * time.Millisecond)
		rel()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := pool.RemoveWorker(ctx, "bot-1"); err != nil {
		t.Fatalf("RemoveWorker drain failed: %v", err)
	}
}

func TestBotManagerAddListTestRemove(t *testing.T) {
	t.Setenv("AERODRIVE_ALLOW_HEADLESS_KEY", "1")
	ctx := context.Background()
	store := secrets.NewStore(t.TempDir())
	var mu sync.Mutex
	pool := NewWorkerPool(config.ModeHybridBot, nil)
	prov := &fakeBotProvisioner{}
	mgr := NewBotManager(store, &mu, pool, prov)

	info, err := mgr.AddBot(ctx, "Fast Bot", "12345:SECRETTOKEN")
	if err != nil {
		t.Fatalf("AddBot failed: %v", err)
	}
	if !prov.lastRights.PostMessages || !prov.lastRights.DeleteMessages || prov.lastRights.BanUsers || prov.lastRights.ManageTopics {
		t.Fatalf("unexpected minimal admin rights: %+v", prov.lastRights)
	}

	bots, err := mgr.ListBots()
	if err != nil || len(bots) != 1 || bots[0].ID != info.ID {
		t.Fatalf("ListBots failed: %+v err=%v", bots, err)
	}

	prov.failValidate = true
	tested, err := mgr.TestBot(ctx, info.ID)
	if err == nil || !tested.Degraded {
		t.Fatalf("expected degraded bot on invalid token, got %+v err=%v", tested, err)
	}

	if err := mgr.RemoveBot(ctx, info.ID); err != nil {
		t.Fatalf("RemoveBot failed: %v", err)
	}
	bots, _ = mgr.ListBots()
	if len(bots) != 0 {
		t.Fatalf("expected 0 bots after removal, got %+v", bots)
	}
}

func TestBotManagerCapAndNilProvisionerGuard(t *testing.T) {
	t.Setenv("AERODRIVE_ALLOW_HEADLESS_KEY", "1")
	ctx := context.Background()
	store := secrets.NewStore(t.TempDir())
	var mu sync.Mutex
	prov := &fakeBotProvisioner{}
	mgr := NewBotManager(store, &mu, NewWorkerPool(config.ModeHybridBot, nil), prov)

	for i := 0; i < MaxBotWorkers; i++ {
		if _, err := mgr.AddBot(ctx, "Bot", fmt.Sprintf("%d:validtoken%d", 10000+i, i)); err != nil {
			t.Fatalf("AddBot %d failed: %v", i, err)
		}
	}
	if _, err := mgr.AddBot(ctx, "Overflow", "99999:overflowtok"); !errors.Is(err, ErrMaxBotsReached) {
		t.Fatalf("expected ErrMaxBotsReached on bot #11, got %v", err)
	}
	if _, err := mgr.AddBot(ctx, "Dup", "10000:validtoken0"); !errors.Is(err, ErrMaxBotsReached) && !errors.Is(err, ErrDuplicateBot) {
		t.Fatalf("expected cap or duplicate error, got %v", err)
	}

	// Verify BotMTProtoClient attaches on pool register and ClearBots closes it cleanly.
	bc := NewBotMTProtoClient(0, "", "")
	p := NewWorkerPool(config.ModeHybridBot, nil)
	p.Register(&Worker{ID: "bot-live", IsBot: true, Enabled: true, Connected: true, Client: bc})
	p.Register(&Worker{ID: "user", IsBot: false, Enabled: true, Connected: true})
	picked, rel, err := p.PickWorker()
	if err != nil || picked.ID != "bot-live" {
		t.Fatalf("expected bot-live from PickWorker, got %+v err=%v", picked, err)
	}
	rel()
	p.ClearBots()
	if err := bc.Run(ctx, nil); err == nil {
		t.Fatalf("expected closed error after ClearBots")
	}
	picked2, rel2, err := p.PickWorker()
	if err != nil || picked2.ID != "user" {
		t.Fatalf("expected user fallback after ClearBots, got %+v err=%v", picked2, err)
	}
	rel2()

	nilMgr := NewBotManager(store, &mu, NewWorkerPool(config.ModeHybridBot, nil), nil)
	if _, err := nilMgr.TestBot(ctx, "any"); err == nil {
		t.Fatalf("expected error on nil provisioner in TestBot")
	}
}
