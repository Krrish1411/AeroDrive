//go:build linux && !android

package secrets

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/hkdf"
)

const (
	linuxSaltFileName     = "secrets.salt"
	linuxHeadlessKeyName  = "headless.key"
)

var linuxHeadlessKeyWarnOnce sync.Once

func loadOrCreateHeadlessKey(dataDir string) ([]byte, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("secrets.headlessKey: mkdir: %w", err)
	}
	_ = os.Chmod(dataDir, 0o700)
	keyPath := filepath.Join(dataDir, linuxHeadlessKeyName)
	if raw, err := os.ReadFile(keyPath); err == nil {
		if len(raw) != aesKeySize {
			return nil, fmt.Errorf("secrets.headlessKey: corrupted key file %s (got %d bytes, want %d)", keyPath, len(raw), aesKeySize)
		}
		linuxHeadlessKeyWarnOnce.Do(func() {
			log.Printf("aerodrive: warning: desktop keyring unavailable; using file-backed headless key (%s, 0600)", keyPath)
		})
		return raw, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("secrets.headlessKey: read: %w", err)
	}
	if _, sErr := os.Stat(filepath.Join(dataDir, secretsFileName)); sErr == nil {
		return nil, fmt.Errorf("secrets.headlessKey: refusing to create new key while %s already exists", secretsFileName)
	}
	key := make([]byte, aesKeySize)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, fmt.Errorf("secrets.headlessKey: rand: %w", err)
	}
	if err := atomicWriteFile(keyPath, key, 0o600); err != nil {
		return nil, fmt.Errorf("secrets.headlessKey: write: %w", err)
	}
	linuxHeadlessKeyWarnOnce.Do(func() {
		log.Printf("aerodrive: warning: desktop keyring unavailable; created file-backed headless key (%s, 0600)", keyPath)
	})
	return key, nil
}

func trySecretServiceKey(dataDir string) ([]byte, bool, error) {
	secretsPath := filepath.Join(dataDir, secretsFileName)
	saltPath := filepath.Join(dataDir, linuxSaltFileName)
	headlessPath := filepath.Join(dataDir, linuxHeadlessKeyName)
	_, secErr := os.Stat(secretsPath)
	_, saltErr := os.Stat(saltPath)
	if _, hErr := os.Stat(headlessPath); hErr == nil {
		k, err := loadOrCreateHeadlessKey(dataDir)
		return k, err == nil, err
	}
	existingKeyringStore := secErr == nil && errors.Is(saltErr, os.ErrNotExist)

	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") == "" {
		if existingKeyringStore {
			return nil, false, errors.New("secrets: desktop keyring session bus unavailable; refusing to downgrade to headless key")
		}
		k, err := loadOrCreateHeadlessKey(dataDir)
		return k, err == nil, err
	}
	if _, err := exec.LookPath("secret-tool"); err != nil {
		if existingKeyringStore {
			return nil, false, errors.New("secrets: secret-tool not found for existing keyring-backed store; refusing to downgrade")
		}
		k, err := loadOrCreateHeadlessKey(dataDir)
		return k, err == nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "secret-tool", "lookup", "application", "aerodrive", "purpose", "secrets-key").Output()
	if err == nil {
		if key, decErr := hex.DecodeString(strings.TrimSpace(string(out))); decErr == nil && len(key) == aesKeySize {
			return key, true, nil
		}
	}
	if existingKeyringStore {
		return nil, false, errors.New("secrets: desktop keyring is locked or timed out; unlock keyring and retry")
	}
	// Only generate and store a new key when secrets.enc does not yet exist.
	key := make([]byte, aesKeySize)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, false, nil
	}
	ctx2, cancel2 := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel2()
	cmd := exec.CommandContext(ctx2, "secret-tool", "store", "--label=AeroDrive Local Secrets Key", "application", "aerodrive", "purpose", "secrets-key")
	cmd.Stdin = bytes.NewBufferString(hex.EncodeToString(key))
	if err := cmd.Run(); err != nil {
		if os.Getenv("AERODRIVE_ALLOW_HEADLESS_KEY") == "1" {
			k, hErr := loadOrCreateHeadlessKey(dataDir)
			return k, hErr == nil, hErr
		}
		return nil, false, fmt.Errorf("secrets: secret-tool store failed while DBUS_SESSION_BUS_ADDRESS is set (unlock keyring or set AERODRIVE_ALLOW_HEADLESS_KEY=1): %w", err)
	}
	return key, true, nil
}

func deriveMachineKey(dataDir string) ([]byte, error) {
	// If no legacy salt file exists yet, prefer the desktop Secret Service keyring when available.
	saltPath := filepath.Join(dataDir, linuxSaltFileName)
	if _, statErr := os.Stat(saltPath); errors.Is(statErr, os.ErrNotExist) {
		key, ok, kErr := trySecretServiceKey(dataDir)
		if kErr != nil {
			return nil, kErr
		}
		if ok {
			return key, nil
		}
		linuxHeadlessKeyWarnOnce.Do(func() {
			log.Printf("aerodrive: warning: secret-tool unavailable; falling back to legacy host-derived key (machine-id HKDF offers weak offline protection — install libsecret/secret-tool for OS keyring security)")
		})
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("secrets.linuxKey: mkdir: %w", err)
	}
	_ = os.Chmod(dataDir, 0o700)
	saltPath = filepath.Join(dataDir, linuxSaltFileName)
	machineID, err := readLinuxMachineID()
	if err != nil {
		return nil, fmt.Errorf("secrets.linuxKey: %w", err)
	}
	salt, err := loadOrCreateSalt(saltPath)
	if err != nil {
		return nil, fmt.Errorf("secrets.linuxKey: %w", err)
	}
	if fi, sErr := os.Stat(saltPath); sErr == nil && fi.Mode().Perm()&0o077 != 0 {
		_ = os.Chmod(saltPath, 0o600)
	}

	info := fmt.Sprintf("aerodrive-secrets-v1:%d", os.Getuid())
	r := hkdf.New(sha256.New, []byte(machineID), salt, []byte(info))

	key := make([]byte, aesKeySize)
	if _, err := io.ReadFull(r, key); err != nil {
		return nil, fmt.Errorf("secrets.linuxKey: hkdf expand: %w", err)
	}
	return key, nil
}

func readLinuxMachineID() (string, error) {
	candidates := []string{"/etc/machine-id", "/var/lib/dbus/machine-id"}
	for _, p := range candidates {
		data, err := os.ReadFile(p)
		if err == nil {
			id := strings.TrimSpace(string(data))
			if id != "" {
				return id, nil
			}
		}
	}
	return "", errors.New("could not read /etc/machine-id or /var/lib/dbus/machine-id")
}

func loadOrCreateSalt(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err == nil && len(data) == aesKeySize {
		return data, nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read salt: %w", err)
	}

	salt := make([]byte, aesKeySize)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, fmt.Errorf("generate salt: %w", err)
	}
	if err := atomicWriteFile(path, salt, filePerm); err != nil {
		return nil, fmt.Errorf("write salt: %w", err)
	}
	return salt, nil
}
