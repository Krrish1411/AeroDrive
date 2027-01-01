//go:build windows

package secrets

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

const dpapiKeyFileName = "secrets.key.dpapi"

var (
	crypt32              = syscall.NewLazyDLL("crypt32.dll")
	kernel32             = syscall.NewLazyDLL("kernel32.dll")
	procCryptProtectData = crypt32.NewProc("CryptProtectData")
	procCryptUnprotect   = crypt32.NewProc("CryptUnprotectData")
	procLocalFree        = kernel32.NewProc("LocalFree")
)

type dataBlob struct {
	cbData uint32
	pbData *byte
}

func deriveMachineKey(dataDir string) ([]byte, error) {
	keyPath := filepath.Join(dataDir, dpapiKeyFileName)
	protected, err := os.ReadFile(keyPath)
	if err == nil {
		key, err := dpapiUnprotect(protected)
		if err != nil {
			return nil, fmt.Errorf("secrets.winKey: unprotect: %w", err)
		}
		if len(key) != aesKeySize {
			memzero(key)
			return nil, fmt.Errorf("secrets.winKey: invalid key length %d", len(key))
		}
		return key, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("secrets.winKey: read dpapi key: %w", err)
	}

	key := make([]byte, aesKeySize)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, fmt.Errorf("secrets.winKey: generate key: %w", err)
	}
	blob, err := dpapiProtect(key)
	if err != nil {
		memzero(key)
		return nil, fmt.Errorf("secrets.winKey: protect: %w", err)
	}
	if err := atomicWriteFile(keyPath, blob, filePerm); err != nil {
		memzero(key)
		return nil, fmt.Errorf("secrets.winKey: write dpapi key: %w", err)
	}
	return key, nil
}

func dpapiProtect(data []byte) ([]byte, error) {
	in := dataBlob{cbData: uint32(len(data)), pbData: &data[0]}
	var out dataBlob
	r, _, err := procCryptProtectData.Call(
		uintptr(unsafe.Pointer(&in)),
		0, 0, 0, 0, 0,
		uintptr(unsafe.Pointer(&out)),
	)
	if r == 0 {
		return nil, err
	}
	slice := unsafe.Slice(out.pbData, out.cbData)
	defer func() {
		clear(slice)
		_, _, _ = procLocalFree.Call(uintptr(unsafe.Pointer(out.pbData)))
	}()
	res := make([]byte, out.cbData)
	copy(res, slice)
	return res, nil
}

func dpapiUnprotect(data []byte) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("empty dpapi blob")
	}
	in := dataBlob{cbData: uint32(len(data)), pbData: &data[0]}
	var out dataBlob
	r, _, err := procCryptUnprotect.Call(
		uintptr(unsafe.Pointer(&in)),
		0, 0, 0, 0, 0,
		uintptr(unsafe.Pointer(&out)),
	)
	if r == 0 {
		return nil, err
	}
	slice := unsafe.Slice(out.pbData, out.cbData)
	defer func() {
		clear(slice)
		_, _, _ = procLocalFree.Call(uintptr(unsafe.Pointer(out.pbData)))
	}()
	res := make([]byte, out.cbData)
	copy(res, slice)
	return res, nil
}
