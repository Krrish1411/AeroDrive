package secrets

import (
	"bytes"
	"errors"
	"os"
	"testing"
)

func TestStoreSealUnsealRoundTripAndNoPlaintext(t *testing.T) {
	t.Setenv("AERODRIVE_ALLOW_HEADLESS_KEY", "1")
	dir := t.TempDir()
	store := NewStore(dir)

	want := SecretsPayload{
		APIID:           12345678,
		APIHash:         "deadbeef0123456789abcdef",
		UserSessionBlob: []byte("secret-mtproto-user-session"),
		BotSessions:     map[string][]byte{"bot-1": []byte("secret-bot-session")},
		BotTokens: []BotCredential{
			{ID: "bot-1", Label: "Worker 1", Token: "12345:AASECRETTOKEN", Username: "aero_w1_bot", Enabled: true},
		},
	}

	if err := store.Seal(want); err != nil {
		t.Fatalf("Seal failed: %v", err)
	}

	info, err := os.Stat(store.Path())
	if err != nil {
		t.Fatalf("stat secrets.enc failed: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("expected secrets.enc perm 0600, got %o", info.Mode().Perm())
	}

	raw, err := os.ReadFile(store.Path())
	if err != nil {
		t.Fatalf("read secrets.enc failed: %v", err)
	}
	if bytes.Contains(raw, []byte(want.APIHash)) || bytes.Contains(raw, []byte("AASECRETTOKEN")) {
		t.Fatalf("plaintext secret leaked in secrets.enc")
	}

	got, err := store.Unseal()
	if err != nil {
		t.Fatalf("Unseal failed: %v", err)
	}
	if got.APIID != want.APIID || got.APIHash != want.APIHash {
		t.Fatalf("api creds mismatch: got %+v", got)
	}
	if !bytes.Equal(got.UserSessionBlob, want.UserSessionBlob) {
		t.Fatalf("user session mismatch")
	}
	if len(got.BotTokens) != 1 || got.BotTokens[0].Token != want.BotTokens[0].Token {
		t.Fatalf("bot tokens mismatch: got %+v", got.BotTokens)
	}
}

func TestStoreMissingReturnsErrNotFound(t *testing.T) {
	store := NewStore(t.TempDir())
	if _, err := store.Unseal(); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestStoreCorruptPreservesFile(t *testing.T) {
	t.Setenv("AERODRIVE_ALLOW_HEADLESS_KEY", "1")
	dir := t.TempDir()
	store := NewStore(dir)
	// Seed a salt-backed store first (a bare secrets.enc without secrets.salt fails closed when DBus keyring is unavailable).
	if err := store.Seal(SecretsPayload{APIID: 1, APIHash: "init"}); err != nil {
		t.Fatalf("seed store failed: %v", err)
	}
	corrupt := append(append([]byte{}, secretsMagic...), []byte("012345678901corrupted-bytes")...)
	if err := os.WriteFile(store.Path(), corrupt, 0o600); err != nil {
		t.Fatalf("write corrupt file failed: %v", err)
	}

	if _, err := store.Unseal(); !errors.Is(err, ErrCorruptedStore) {
		t.Fatalf("expected ErrCorruptedStore, got %v", err)
	}
	if _, err := os.Stat(store.Path()); err != nil {
		t.Fatalf("corrupted secrets.enc should not be deleted, stat err: %v", err)
	}
}

func TestAeroConfigRoundTripStripsSessions(t *testing.T) {
	payload := SecretsPayload{
		APIID:           99887766,
		APIHash:         "abcdef0123456789abcdef01",
		UserSessionBlob: []byte("MUST-NOT-EXPORT-USER-SESSION"),
		BotSessions:     map[string][]byte{"b1": []byte("MUST-NOT-EXPORT-BOT-SESSION")},
		BotTokens: []BotCredential{
			{ID: "b1", Label: "Bot 1", Token: "9999:TOK", Username: "aero_b1", Enabled: true},
		},
	}
	settings := map[string]any{"theme": "dark", "ram_cap_mb": 256}

	blob, err := ExportAeroConfig(payload, settings, "strong-pass-123!")
	if err != nil {
		t.Fatalf("ExportAeroConfig failed: %v", err)
	}
	if !bytes.HasPrefix(blob, aeroConfigMagic) {
		t.Fatalf("missing AERO_CFG_V1 header")
	}

	if _, err := ImportAeroConfig(blob, "wrong-pass"); !errors.Is(err, ErrInvalidPassphrase) {
		t.Fatalf("expected ErrInvalidPassphrase, got %v", err)
	}

	imported, err := ImportAeroConfig(blob, "strong-pass-123!")
	if err != nil {
		t.Fatalf("ImportAeroConfig failed: %v", err)
	}
	if imported.APIID != payload.APIID || imported.APIHash != payload.APIHash {
		t.Fatalf("imported api creds mismatch: %+v", imported)
	}
	if len(imported.BotTokens) != 1 || imported.BotTokens[0].Token != "9999:TOK" {
		t.Fatalf("imported bot tokens mismatch: %+v", imported.BotTokens)
	}
	if imported.Settings["theme"] != "dark" {
		t.Fatalf("imported settings mismatch: %+v", imported.Settings)
	}
}

func TestAeroConfigInvalidHeader(t *testing.T) {
	if _, err := ImportAeroConfig([]byte("BAD_MAGIC"), "pw"); !errors.Is(err, ErrInvalidAeroConfig) {
		t.Fatalf("expected ErrInvalidAeroConfig, got %v", err)
	}
}
