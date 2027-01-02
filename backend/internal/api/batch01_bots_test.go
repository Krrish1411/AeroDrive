package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/krrish1411/aerodrive/backend/internal/config"
	"github.com/krrish1411/aerodrive/backend/internal/secrets"
	"github.com/krrish1411/aerodrive/backend/internal/tg"
)

type leakyBotProvisioner struct {
	secret string
}

func (p leakyBotProvisioner) ValidateBotToken(context.Context, string) (int64, string, error) {
	return 0, "", fmt.Errorf(`Get "https://api.telegram.org/bot%s/getMe": dial tcp: no such host`, p.secret)
}

func (p leakyBotProvisioner) PromoteBotAdmin(context.Context, int64, tg.BotAdminRights) error {
	return nil
}

func TestHandleAddAndTestBotStandardEnvelopeAndRedaction(t *testing.T) {
	t.Setenv("AERODRIVE_ALLOW_HEADLESS_KEY", "1")
	secret := "12345678:AABBCCDD_LeakedBotSecret"
	store := secrets.NewStore(t.TempDir())
	var mu sync.Mutex
	if err := store.Seal(secrets.SecretsPayload{
		APIID:     123456,
		APIHash:   "0123456789abcdef0123456789abcdef",
		BotTokens: []secrets.BotCredential{{ID: "bot-1", Label: "B1", Token: secret, Username: "b1", Enabled: true}},
	}); err != nil {
		t.Fatalf("Seal: %v", err)
	}
	srv := &Server{tgDeps: tgDeps{botMgr: tg.NewBotManager(store, &mu, tg.NewWorkerPool(config.ModeHybridBot, nil), leakyBotProvisioner{secret: secret})}}

	// M-C01: AddBot error must redact secret token.
	addReq := httptest.NewRequest(http.MethodPost, "/api/v1/bots", bytes.NewBufferString(`{"label":"B2","token":"`+secret+`"}`))
	addRec := httptest.NewRecorder()
	srv.handleAddBot(addRec, addReq)
	if addRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", addRec.Code)
	}
	if strings.Contains(addRec.Body.String(), secret) {
		t.Fatalf("M-C01 regression: handleAddBot leaked bot token: %s", addRec.Body.String())
	}

	// M2-H31 & M-C01: TestBot 502 must use {error: {code, message}} envelope and redact token.
	testReq := httptest.NewRequest(http.MethodPost, "/api/v1/bots/bot-1/test", nil)
	testReq.SetPathValue("id", "bot-1")
	testRec := httptest.NewRecorder()
	srv.handleTestBot(testRec, testReq)
	if testRec.Code != http.StatusBadGateway {
		t.Fatalf("expected 502, got %d", testRec.Code)
	}
	if strings.Contains(testRec.Body.String(), secret) {
		t.Fatalf("M-C01 regression: handleTestBot leaked bot token: %s", testRec.Body.String())
	}
	var env struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(testRec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode envelope: %v", err)
	}
	if env.Error.Code != "BOT_TEST_FAILED" || env.Error.Message == "" {
		t.Fatalf("M2-H31 regression: expected standard {error:{code,message}} envelope, got %s", testRec.Body.String())
	}
}
