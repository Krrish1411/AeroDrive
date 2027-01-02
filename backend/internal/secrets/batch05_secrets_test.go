package secrets

import (
	"bytes"
	"errors"
	"os"
	"testing"
)

func TestStoreUnsealFailsClosedWithoutSilentBackupFallback(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir)
	fixedKey := bytes.Repeat([]byte{0x42}, aesKeySize)
	s.keyFn = func(string) ([]byte, error) {
		cp := make([]byte, len(fixedKey))
		copy(cp, fixedKey)
		return cp, nil
	}

	// Write v1 then v2 so secrets.enc.bak holds v1.
	if err := s.Seal(SecretsPayload{APIID: 111, APIHash: "oldhash"}); err != nil {
		t.Fatalf("seal v1: %v", err)
	}
	if err := s.Seal(SecretsPayload{APIID: 222, APIHash: "newhash"}); err != nil {
		t.Fatalf("seal v2: %v", err)
	}
	// Corrupt primary secrets.enc.
	if err := os.WriteFile(s.Path(), []byte("tampered-secrets-data"), 0o600); err != nil {
		t.Fatalf("corrupt primary: %v", err)
	}
	if _, err := s.Unseal(); !errors.Is(err, ErrCorruptedStore) {
		t.Fatalf("expected Unseal to fail closed with ErrCorruptedStore, got %v", err)
	}
	// Explicit backup recovery still works when requested.
	recovered, err := s.RestoreFromBackup()
	if err != nil || recovered.APIID != 111 {
		t.Fatalf("expected explicit RestoreFromBackup APIID=111, got %+v err=%v", recovered, err)
	}
}
