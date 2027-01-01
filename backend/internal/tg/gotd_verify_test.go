package tg

import (
	"context"
	"errors"
	"testing"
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
