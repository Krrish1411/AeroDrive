package thumbs

import (
	"bytes"
	"crypto/rand"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
)

func TestGenerateThumbnailRAMAndWebPValidation(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 800, 600))
	for y := 0; y < 600; y++ {
		for x := 0; x < 800; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x % 256), G: uint8(y % 256), B: 128, A: 255})
		}
	}
	var src bytes.Buffer
	if err := png.Encode(&src, img); err != nil {
		t.Fatalf("png.Encode failed: %v", err)
	}

	thumb, err := GenerateThumbnailRAM(bytes.NewReader(src.Bytes()))
	if err != nil {
		t.Fatalf("GenerateThumbnailRAM failed: %v", err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(thumb))
	if err != nil {
		t.Fatalf("DecodeConfig failed: %v", err)
	}
	if cfg.Width != 640 || cfg.Height != 480 {
		t.Fatalf("expected 640x480 thumb, got %dx%d", cfg.Width, cfg.Height)
	}

	validWebP := append([]byte("RIFF\x24\x00\x00\x00WEBPVP8 "), make([]byte, 28)...)
	if err := ValidateClientWebP(validWebP); err != nil {
		t.Fatalf("valid webp rejected: %v", err)
	}
	if err := ValidateClientWebP([]byte("NOT_WEBP_DATA")); !errors.Is(err, ErrInvalidThumbWebP) {
		t.Fatalf("expected ErrInvalidThumbWebP, got %v", err)
	}
	if err := ValidateClientWebP(make([]byte, MaxClientThumbBytes+1)); !errors.Is(err, ErrThumbTooLarge) {
		t.Fatalf("expected ErrThumbTooLarge, got %v", err)
	}
}

func TestPackBuilderAndEncryptedVATP(t *testing.T) {
	var flushed []BuiltPack
	builder := NewPackBuilder(func(pack BuiltPack) error {
		flushed = append(flushed, pack)
		return nil
	})

	// Flush on 80-item threshold
	for i := 0; i < MaxPackItems; i++ {
		if _, err := builder.Add("n", []byte{byte(i), 1, 2, 3}, nil); err != nil {
			t.Fatalf("Add %d failed: %v", i, err)
		}
	}
	if len(flushed) != 1 || len(flushed[0].Entries) != MaxPackItems || flushed[0].Encrypted {
		t.Fatalf("expected 1 plaintext pack of %d entries, got %d packs", MaxPackItems, len(flushed))
	}
	e := flushed[0].Entries[5]
	got, err := ExtractFromPack(flushed[0].Payload, e.Offset, e.Size)
	if err != nil || !bytes.Equal(got, []byte{5, 1, 2, 3}) {
		t.Fatalf("ExtractFromPack mismatch: got=%v err=%v", got, err)
	}

	// Encrypted .vatp pack uses ADVC0003 header
	mk := make([]byte, crypto.VaultKeySize)
	_, _ = rand.Read(mk)
	if err := builder.AddBatchForTest("v1", []byte("SECRET_THUMB"), mk); err != nil {
		t.Fatalf("vault flush failed: %v", err)
	}
	if len(flushed) != 2 || !flushed[1].Encrypted || !bytes.HasPrefix(flushed[1].Payload, []byte("ADVC0003")) {
		t.Fatalf("expected ADVC0003 encrypted .vatp pack")
	}
}

func (b *PackBuilder) AddBatchForTest(id string, data, mk []byte) error {
	if _, err := b.Add(id, data, mk); err != nil {
		return err
	}
	return b.Flush(mk)
}

func TestThumbCacheNormalDiskAndVaultRAMWipe(t *testing.T) {
	dir := t.TempDir()
	cache := NewThumbCache(dir, 100, 100)

	cache.Put("normal", "n1", bytes.Repeat([]byte{0x1}, 60))
	cache.Put("normal", "n2", bytes.Repeat([]byte{0x2}, 60)) // evicts n1
	if _, ok := cache.Get("normal", "n2"); !ok {
		t.Fatalf("expected n2 in disk cache")
	}
	if _, err := os.Stat(filepath.Join(dir, "n1.thumb")); !os.IsNotExist(err) {
		t.Fatalf("expected n1 evicted from disk cache")
	}

	cache.Put("vault", "v1", []byte("VAULT_SECRET_THUMB"))
	if _, err := os.Stat(filepath.Join(dir, "v1.thumb")); !os.IsNotExist(err) {
		t.Fatalf("vault thumbnail MUST NEVER touch disk")
	}
	if got, ok := cache.Get("vault", "v1"); !ok || string(got) != "VAULT_SECRET_THUMB" {
		t.Fatalf("expected vault thumb in RAM cache")
	}
	cache.WipeVaultCache()
	if _, ok := cache.Get("vault", "v1"); ok {
		t.Fatalf("expected vault RAM cache empty after WipeVaultCache")
	}
}

func TestThumbCacheHydratesDiskLRUOnRestartAndHardensFilename(t *testing.T) {
	dir := t.TempDir()
	// Pre-populate two files totaling 120 bytes > 100-byte cap.
	_ = os.WriteFile(filepath.Join(dir, "old.thumb"), bytes.Repeat([]byte{0x1}, 60), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "new.thumb"), bytes.Repeat([]byte{0x2}, 60), 0o600)

	// Ensure hydration immediately evicts down to <= 100 bytes.
	c := NewThumbCache(dir, 100, 100)
	if c.diskUsed > 100 {
		t.Fatalf("expected hydrated diskUsed <= 100, got %d", c.diskUsed)
	}

	got := safeFileName("../../etc/passwd")
	if !strings.HasPrefix(got, "______etc_passwd_") || !strings.HasSuffix(got, ".thumb") {
		t.Fatalf("expected sanitized filename with collision-free hash suffix, got %q", got)
	}
}
