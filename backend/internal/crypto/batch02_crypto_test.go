package crypto

import (
	"context"
	"crypto/rand"
	"errors"
	"math"
	"sync/atomic"
	"testing"
	"time"
)

func TestVaultKeyHolderLockDoesNotWipeConcurrentUnlock(t *testing.T) {
	mk1 := make([]byte, VaultKeySize)
	mk2 := make([]byte, VaultKeySize)
	_, _ = rand.Read(mk1)
	_, _ = rand.Read(mk2)

	var onLockCalls atomic.Int32
	holder := NewVaultKeyHolder(0, func(string) { onLockCalls.Add(1) })
	entered := make(chan struct{})
	release := make(chan struct{})
	holder.SetOnBeforeLock(func(string) {
		close(entered)
		<-release
	})
	if err := holder.Unlock(mk1); err != nil {
		t.Fatalf("Unlock mk1: %v", err)
	}
	lockDone := make(chan struct{})
	go func() {
		holder.Lock("timeout")
		close(lockDone)
	}()
	<-entered
	// Concurrent fresh unlock happens while onBeforeLock is still running.
	if err := holder.Unlock(mk2); err != nil {
		t.Fatalf("Unlock mk2: %v", err)
	}
	close(release)
	<-lockDone

	if !holder.IsUnlocked() {
		t.Fatal("M-H09 regression: stale Lock wiped concurrent fresh Unlock")
	}
	if onLockCalls.Load() != 0 {
		t.Fatalf("expected stale Lock not to invoke onLock, got %d", onLockCalls.Load())
	}
	got, err := holder.CopyKeyNoTouch()
	if err != nil {
		t.Fatalf("CopyKeyNoTouch: %v", err)
	}
	for i := range mk2 {
		if got[i] != mk2[i] {
			t.Fatal("expected freshly unlocked mk2 to remain intact")
		}
	}
}

func TestVaultKeyHolderSkipBeforeLockReasons(t *testing.T) {
	for _, reason := range []string{"manual_flushed", "force_discard", "logout", "session_expired", "setup_error"} {
		var beforeCalls atomic.Int32
		holder := NewVaultKeyHolder(0, nil)
		holder.SetOnBeforeLock(func(string) { beforeCalls.Add(1) })
		mk := make([]byte, VaultKeySize)
		if err := holder.Unlock(mk); err != nil {
			t.Fatalf("Unlock: %v", err)
		}
		holder.Lock(reason)
		if beforeCalls.Load() != 0 {
			t.Fatalf("M3-H06 regression: expected onBeforeLock skipped for reason %q, got %d", reason, beforeCalls.Load())
		}
		if holder.IsUnlocked() {
			t.Fatalf("expected holder locked for reason %q", reason)
		}
	}
}

func TestCopyKeyNoTouchDoesNotResetTimer(t *testing.T) {
	locked := make(chan struct{}, 1)
	holder := NewVaultKeyHolder(120*time.Millisecond, func(string) {
		select {
		case locked <- struct{}{}:
		default:
		}
	})
	mk := make([]byte, VaultKeySize)
	if err := holder.Unlock(mk); err != nil {
		t.Fatalf("Unlock: %v", err)
	}
	time.Sleep(60 * time.Millisecond)
	if _, err := holder.CopyKeyNoTouch(); err != nil {
		t.Fatalf("CopyKeyNoTouch: %v", err)
	}
	select {
	case <-locked:
	case <-time.After(180 * time.Millisecond):
		t.Fatal("M-L05 regression: CopyKeyNoTouch extended the auto-lock timer")
	}
}

func TestUnwrapKeyRejectsNon32ByteMasterKey(t *testing.T) {
	kek := make([]byte, VaultKeySize)
	_, _ = rand.Read(kek)
	wrapped, err := wrapKey([]byte("too-short-16byte"), kek)
	if err != nil {
		t.Fatalf("wrapKey: %v", err)
	}
	if mk, err := unwrapKey(wrapped, kek); !errors.Is(err, ErrVaultTampered) || mk != nil {
		t.Fatalf("M2-M57 regression: expected ErrVaultTampered for 16-byte key, got len=%d err=%v", len(mk), err)
	}
}

func TestDecryptRangeOverflowAndZeroLenChecks(t *testing.T) {
	mk := make([]byte, VaultKeySize)
	hdr := ADVCHeader{Version: 3, PlainBlockSize: ADVCPlainBlockSize, CipherBlockSize: ADVCCipherBlockSz}
	fetched := false
	fetch := func(_ context.Context, offset, length int64) ([]byte, error) {
		fetched = true
		if offset < 0 || length < 0 {
			return nil, errors.New("negative fetch offset")
		}
		enc := EncodeADVCHeader(hdr)
		return enc[:], nil
	}

	// M3-H34: huge offset must fail before calling fetchCipher.
	if _, err := DecryptRangeWithHeader(context.Background(), fetch, mk, hdr, 9223372036854775800, 1); err == nil {
		t.Fatal("M3-H34 regression: expected overflow error for huge plainOffset")
	}
	if fetched {
		t.Fatal("M3-H34 regression: fetchCipher was called before overflow validation")
	}

	// M3-L01: plainLen == 0 must reject invalid master key and bad header.
	if _, err := DecryptRange(context.Background(), fetch, []byte("bad"), 0, 0); err == nil {
		t.Fatal("M3-L01 regression: expected error for invalid masterKey on 0-byte read")
	}
	badFetch := func(context.Context, int64, int64) ([]byte, error) {
		return []byte("not-a-valid-advc-header"), nil
	}
	if _, err := DecryptRange(context.Background(), badFetch, mk, 0, 0); !errors.Is(err, ErrVaultTampered) {
		t.Fatalf("M3-L01 regression: expected ErrVaultTampered on corrupt header 0-byte read, got %v", err)
	}
}

func TestEncryptedSizeSaturatesOnOverflow(t *testing.T) {
	got := EncryptedSize(math.MaxInt64)
	if got != math.MaxInt64 {
		t.Fatalf("M3-M69 regression: expected math.MaxInt64 saturation, got %d", got)
	}
}
