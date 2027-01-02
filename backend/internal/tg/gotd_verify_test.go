package tg

import (
	"context"
	"errors"
	"testing"

	gotd "github.com/gotd/td/tg"
)

func TestIsChannelGoneErr(t *testing.T) {
	gone := []error{
		errors.New("rpcDoRequest: rpc error code 400: CHANNEL_INVALID"),
		errors.New("CHANNEL_PRIVATE"),
		errors.New("CHANNEL_MISSING: channel 123 absent from dialogs"),
		errors.New("CHANNEL_PUBLIC_GROUP_NA"),
		errors.New("CHAT_ID_INVALID"),
		errors.New("PEER_ID_INVALID"),
	}
	for _, err := range gone {
		if !isChannelGoneErr(err) {
			t.Fatalf("expected isChannelGoneErr(%q) = true", err)
		}
	}
	transient := []error{
		nil,
		context.DeadlineExceeded,
		errors.New("storage channel not found"),
		ErrDialogScanTruncated,
		errors.New("dial tcp 149.154.167.50:443: i/o timeout"),
	}
	for _, err := range transient {
		if isChannelGoneErr(err) {
			t.Fatalf("expected isChannelGoneErr(%v) = false", err)
		}
	}
}

func TestVerifyActiveChannelFallsBackOnChannelInvalid(t *testing.T) {
	origDirect := resolveChannelDirectFn
	origFind := findChannelByIDFn
	defer func() {
		resolveChannelDirectFn = origDirect
		findChannelByIDFn = origFind
	}()

	const chID = int64(987654321)
	const staleHash = int64(1111)
	const freshHash = int64(2222)
	channelHashCache.Store(channelHashCacheKey("user", chID), staleHash)

	directCalled := false
	findCalled := false
	resolveChannelDirectFn = func(_ context.Context, _ *gotd.Client, id, hash int64) (*gotd.Channel, error) {
		directCalled = true
		if id != chID || hash != staleHash {
			t.Fatalf("unexpected direct args: id=%d hash=%d", id, hash)
		}
		return nil, errors.New("rpcDoRequest: rpc error code 400: CHANNEL_INVALID")
	}
	findChannelByIDFn = func(_ context.Context, _ *gotd.Client, id int64) (*gotd.Channel, error) {
		findCalled = true
		if id != chID {
			t.Fatalf("unexpected find id=%d", id)
		}
		return &gotd.Channel{ID: chID, AccessHash: freshHash, Title: "Recovered"}, nil
	}

	ch, err := verifyChannelWithFallback(context.Background(), nil, chID, staleHash)
	if err != nil {
		t.Fatalf("expected fallback to succeed, got err=%v", err)
	}
	if !directCalled || !findCalled {
		t.Fatalf("expected both direct (%v) and dialog fallback (%v) to run", directCalled, findCalled)
	}
	if ch == nil || ch.AccessHash != freshHash {
		t.Fatalf("expected refreshed access hash %d, got %+v", freshHash, ch)
	}
	v, ok := channelHashCache.Load(channelHashCacheKey("user", chID))
	if !ok || v.(int64) != freshHash {
		t.Fatalf("expected channelHashCache updated to %d, got %v (ok=%v)", freshHash, v, ok)
	}
}
