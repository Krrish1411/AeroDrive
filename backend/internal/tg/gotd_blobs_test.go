package tg

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/krrish1411/aerodrive/backend/internal/secrets"
)

func TestParseBlobRef(t *testing.T) {
	chatID, msgID, err := parseBlobRef("123456:78")
	if err != nil || chatID != 123456 || msgID != 78 {
		t.Fatalf("unexpected parse result: chatID=%d msgID=%d err=%v", chatID, msgID, err)
	}
	chatID, msgID, err = parseBlobRef("0:12")
	if err != nil || chatID != 0 || msgID != 12 {
		t.Fatalf("unexpected Saved Messages parse: chatID=%d msgID=%d err=%v", chatID, msgID, err)
	}
	for _, bad := range []string{"", "123", "abc:1", "0:0", "0:-5", "1:2:3"} {
		if _, _, err := parseBlobRef(bad); err == nil {
			t.Fatalf("expected error for invalid blobID %q", bad)
		}
	}
}

func TestGotdBlobStoreValidationAndUnconfiguredSession(t *testing.T) {
	store := secrets.NewStore(t.TempDir())
	bs := NewGotdBlobStore(store, &sync.Mutex{}, nil, nil)
	ctx := context.Background()

	if _, err := bs.FetchBlobRange(ctx, "0:1", -1, 10); err == nil {
		t.Fatal("expected error for negative offset")
	}
	if _, err := bs.FetchBlobRange(ctx, "0:1", 0, 0); err == nil {
		t.Fatal("expected error for zero length")
	}
	if _, err := bs.FetchBlobRange(ctx, "0:1", 0, 16); err == nil || !strings.Contains(err.Error(), "not configured") {
		t.Fatalf("expected unconfigured session error, got %v", err)
	}
	if _, _, _, _, err := bs.CommitVolume(ctx, "zip_volume", nil); err == nil {
		t.Fatal("expected error for nil reader")
	}
	if _, _, _, _, err := bs.CommitVolume(ctx, "zip_volume", bytes.NewReader([]byte("x"))); err == nil || !strings.Contains(err.Error(), "not configured") {
		t.Fatalf("expected unconfigured session error on CommitVolume, got %v", err)
	}
}
