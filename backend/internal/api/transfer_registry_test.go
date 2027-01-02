package api

import (
	"context"
	"testing"
	"time"
)

func TestCancelDriveTransfersWaitsForDrain(t *testing.T) {
	s := &Server{}
	ctx, cancel := context.WithCancel(context.Background())
	s.registerDriveTransferCancel("vault-job-1", "vault", cancel)

	exited := make(chan struct{})
	go func() {
		defer s.unregisterTransferCancel("vault-job-1")
		defer close(exited)
		<-ctx.Done()
		time.Sleep(150 * time.Millisecond)
	}()

	cancelled := s.cancelDriveTransfers("vault")
	if cancelled != 1 {
		t.Fatalf("expected 1 cancelled transfer, got %d", cancelled)
	}
	if got := s.activeDriveTransferCount("vault"); got != 1 {
		t.Fatalf("expected activeDriveTransferCount(vault)=1 immediately after cancelDriveTransfers, got %d", got)
	}

	<-exited
	if got := s.activeDriveTransferCount("vault"); got != 0 {
		t.Fatalf("expected activeDriveTransferCount(vault)=0 after goroutine unregisters, got %d", got)
	}
}
