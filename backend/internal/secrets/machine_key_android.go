//go:build android

package secrets

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
)

const (
	androidKeyEnvVar       = "AERODRIVE_ANDROID_KEYSTORE_KEY"
	legacyAndroidKeyEnvVar = "AERODRIVE_STORAGE_KEY"
)

var (
	androidKeyMu  sync.Mutex
	androidKeyBuf []byte
)

// SetAndroidWrappingKey installs the 32-byte hardware-backed AndroidKeyStore key in RAM.
func SetAndroidWrappingKey(key []byte) error {
	if len(key) != aesKeySize {
		return fmt.Errorf("secrets.androidKey: expected %d bytes, got %d", aesKeySize, len(key))
	}
	androidKeyMu.Lock()
	defer androidKeyMu.Unlock()
	if androidKeyBuf != nil {
		memzero(androidKeyBuf)
	}
	androidKeyBuf = make([]byte, aesKeySize)
	copy(androidKeyBuf, key)
	return nil
}

func deriveMachineKey(_ string) ([]byte, error) {
	androidKeyMu.Lock()
	defer androidKeyMu.Unlock()

	if len(androidKeyBuf) == aesKeySize {
		out := make([]byte, aesKeySize)
		copy(out, androidKeyBuf)
		return out, nil
	}

	raw := strings.TrimSpace(os.Getenv(androidKeyEnvVar))
	if raw == "" {
		raw = strings.TrimSpace(os.Getenv(legacyAndroidKeyEnvVar))
	}
	if raw == "" {
		return nil, errors.New("secrets.androidKey: keystore wrapping key not provided")
	}
	_ = os.Unsetenv(androidKeyEnvVar)
	_ = os.Unsetenv(legacyAndroidKeyEnvVar)

	decoded, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return nil, fmt.Errorf("secrets.androidKey: decode base64 key: %w", err)
	}
	if len(decoded) != aesKeySize {
		memzero(decoded)
		return nil, fmt.Errorf("secrets.androidKey: invalid key length %d", len(decoded))
	}

	androidKeyBuf = make([]byte, aesKeySize)
	copy(androidKeyBuf, decoded)
	return decoded, nil
}
