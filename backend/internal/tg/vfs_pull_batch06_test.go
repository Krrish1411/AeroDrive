package tg

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
)

func TestPullTryLockReturnsErrPullInProgress(t *testing.T) {
	b := &GotdBlobStore{}
	release, ok := b.tryAcquirePull()
	if !ok {
		t.Fatalf("expected first pull lock to succeed")
	}
	defer release()

	_, err := b.PullLatestVFSSnapshots(context.Background(), nil, "", false)
	if !errors.Is(err, ErrPullInProgress) {
		t.Fatalf("expected ErrPullInProgress while pull lock held, got %v", err)
	}
}

func TestBlobStoreLiveVaultUnlockedCheck(t *testing.T) {
	b := &GotdBlobStore{}
	var unlocked atomic.Bool
	b.SetVaultUnlockedFn(unlocked.Load)
	if b.isVaultUnlockedLive(false) {
		t.Fatalf("expected locked initially")
	}
	unlocked.Store(true)
	if !b.isVaultUnlockedLive(false) {
		t.Fatalf("expected live callback to report unlocked=true even with stale fallback=false")
	}
}

func TestIsValidVaultHeaderJSON(t *testing.T) {
	if isValidVaultHeaderJSON(nil) || isValidVaultHeaderJSON([]byte(`{}`)) || isValidVaultHeaderJSON([]byte(`not-json`)) {
		t.Fatalf("expected invalid vault headers to be rejected")
	}
	valid := []byte(`{"pw_salt":"a","pw_wrapped_mk":"b","seed_salt":"c","seed_wrapped_mk":"d"}`)
	if !isValidVaultHeaderJSON(valid) {
		t.Fatalf("expected valid VaultHeader JSON to pass")
	}
}
