package crypto

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"sync/atomic"
	"testing"
	"time"
)

func TestValidatePasswordRules(t *testing.T) {
	weak := []string{"Short1!", "alllowercase1!", "ALLUPPERCASE1!", "NoDigitsHere!", "NoSymbol1234"}
	for _, pw := range weak {
		if err := ValidatePassword(pw); !errors.Is(err, ErrWeakPassword) {
			t.Fatalf("expected ErrWeakPassword for %q, got %v", pw, err)
		}
	}
	if err := ValidatePassword("StrongPass#2026"); err != nil {
		t.Fatalf("valid password rejected: %v", err)
	}
}

func TestVaultHeaderBIP39AndPasswordChange(t *testing.T) {
	hdr, mnemonic, mk, err := CreateVaultHeader("StrongPass#2026")
	if err != nil {
		t.Fatalf("CreateVaultHeader failed: %v", err)
	}
	defer clear(mk)

	if err := ValidateMnemonic24(mnemonic); err != nil {
		t.Fatalf("generated mnemonic invalid: %v", err)
	}
	if err := ValidateMnemonic24("wrong words only"); !errors.Is(err, ErrInvalidMnemonic) {
		t.Fatalf("expected ErrInvalidMnemonic, got %v", err)
	}

	mkByPW, err := UnlockWithPassword(hdr, "StrongPass#2026")
	if err != nil || !bytes.Equal(mk, mkByPW) {
		t.Fatalf("UnlockWithPassword mismatch: err=%v", err)
	}
	mkBySeed, err := UnlockWithMnemonic(hdr, mnemonic)
	if err != nil || !bytes.Equal(mk, mkBySeed) {
		t.Fatalf("UnlockWithMnemonic mismatch: err=%v", err)
	}

	updated, err := ChangePassword(hdr, "StrongPass#2026", "", "NewStrong#9999")
	if err != nil {
		t.Fatalf("ChangePassword failed: %v", err)
	}
	if _, err := UnlockWithPassword(updated, "StrongPass#2026"); !errors.Is(err, ErrInvalidPassword) {
		t.Fatalf("old password should fail after ChangePassword")
	}
	mkNew, err := UnlockWithPassword(updated, "NewStrong#9999")
	if err != nil || !bytes.Equal(mk, mkNew) {
		t.Fatalf("new password did not unwrap SAME master key: err=%v", err)
	}
}

func TestVaultKeyHolderAutoLock(t *testing.T) {
	var locked atomic.Bool
	holder := NewVaultKeyHolder(40*time.Millisecond, func(reason string) {
		if reason == "timeout" {
			locked.Store(true)
		}
	})

	mk := bytes.Repeat([]byte{0xAB}, VaultKeySize)
	if err := holder.Unlock(mk); err != nil {
		t.Fatalf("Unlock failed: %v", err)
	}
	if !holder.IsUnlocked() {
		t.Fatalf("expected unlocked")
	}
	time.Sleep(80 * time.Millisecond)
	if !locked.Load() || holder.IsUnlocked() {
		t.Fatalf("expected auto-lock after inactivity timeout")
	}
	if _, err := holder.CopyKey(); !errors.Is(err, ErrVaultLocked) {
		t.Fatalf("expected ErrVaultLocked, got %v", err)
	}
}

func TestADVCEncryptSeekAndTamperDetection(t *testing.T) {
	ctx := context.Background()
	masterKey := make([]byte, VaultKeySize)
	_, _ = rand.Read(masterKey)

	// 400 KB plaintext (~6.25 blocks)
	plaintext := make([]byte, 400*1024)
	_, _ = rand.Read(plaintext)

	encReader, err := NewADVCEncryptReader(bytes.NewReader(plaintext), masterKey)
	if err != nil {
		t.Fatalf("NewADVCEncryptReader failed: %v", err)
	}
	ciphertext, err := io.ReadAll(encReader)
	if err != nil {
		t.Fatalf("ReadAll ciphertext failed: %v", err)
	}
	if int64(len(ciphertext)) != EncryptedSize(int64(len(plaintext))) {
		t.Fatalf("encrypted size mismatch: got %d want %d", len(ciphertext), EncryptedSize(int64(len(plaintext))))
	}

	fetch := func(_ context.Context, offset, length int64) ([]byte, error) {
		end := offset + length
		if end > int64(len(ciphertext)) {
			end = int64(len(ciphertext))
		}
		out := make([]byte, end-offset)
		copy(out, ciphertext[offset:end])
		return out, nil
	}

	// Unaligned random seek spanning block boundaries (offset 131,111 len 70,000)
	got, err := DecryptRange(ctx, fetch, masterKey, 131_111, 70_000)
	if err != nil {
		t.Fatalf("DecryptRange failed: %v", err)
	}
	if !bytes.Equal(got, plaintext[131_111:131_111+70_000]) {
		t.Fatalf("unaligned seek plaintext mismatch")
	}

	// Flip 1 byte in block #5 -> MUST fail with ErrVaultTampered.
	tampered := append([]byte{}, ciphertext...)
	tampered[ADVCHeaderSize+5*ADVCCipherBlockSz+42] ^= 0xFF
	fetchTampered := func(_ context.Context, offset, length int64) ([]byte, error) {
		end := offset + length
		if end > int64(len(tampered)) {
			end = int64(len(tampered))
		}
		return append([]byte{}, tampered[offset:end]...), nil
	}
	if _, err := DecryptRange(ctx, fetchTampered, masterKey, 5*ADVCPlainBlockSize, 1024); !errors.Is(err, ErrVaultTampered) {
		t.Fatalf("expected ErrVaultTampered on flipped byte in block #5, got %v", err)
	}
}
