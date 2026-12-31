package api

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
)

func TestVaultRateLimitBackoffAndReset(t *testing.T) {
	resetVaultRateLimit()
	defer resetVaultRateLimit()

	for i := 0; i < 3; i++ {
		recordVaultFailure()
		if _, blocked := checkVaultRateLimit(); blocked {
			t.Fatalf("attempt %d should not be blocked yet", i+1)
		}
	}
	recordVaultFailure()
	retryAfter, blocked := checkVaultRateLimit()
	if !blocked || retryAfter < 1 {
		t.Fatalf("expected 4th failure to trigger backoff, got blocked=%v retryAfter=%d", blocked, retryAfter)
	}
	resetVaultRateLimit()
	if _, blocked := checkVaultRateLimit(); blocked {
		t.Fatalf("expected resetVaultRateLimit to clear lockout")
	}
}

func TestVaultStreamTicketEpochInvalidation(t *testing.T) {
	now := time.Now()
	secret := "test-launch-token"
	vaultTicket, _ := IssueStreamTicketWithEpoch(secret, "vault", "v-node-1", time.Hour, 5, now)
	normalTicket, _ := IssueStreamTicketWithEpoch(secret, "normal", "n-node-1", time.Hour, 5, now)

	if !VerifyStreamTicketWithEpoch(secret, vaultTicket, "vault", "v-node-1", 5, now) {
		t.Fatalf("expected vault ticket valid at matching epoch 5")
	}
	if VerifyStreamTicketWithEpoch(secret, vaultTicket, "vault", "v-node-1", 6, now) {
		t.Fatalf("expected vault ticket invalidated after epoch bump to 6")
	}
	if !VerifyStreamTicketWithEpoch(secret, normalTicket, "normal", "n-node-1", 6, now) {
		t.Fatalf("expected normal ticket unaffected by vault epoch bump")
	}
}

func TestWriteVaultHeaderAtomicDurable(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "vault_header.json")
	hdr, _, mk, err := crypto.CreateVaultHeader("StrongPass!123")
	if err != nil {
		t.Fatalf("CreateVaultHeader failed: %v", err)
	}
	clear(mk)

	if err := writeVaultHeaderAtomic(target, hdr); err != nil {
		t.Fatalf("writeVaultHeaderAtomic failed: %v", err)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatalf("stat failed: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 perms, got %o", info.Mode().Perm())
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != "vault_header.json" {
		t.Fatalf("expected no leftover temp files, got %+v", entries)
	}
}
