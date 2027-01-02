package api

import (
	"context"
	"time"
)

// CancelAllActiveTransfers cancels all normal and vault transfers and waits up to wait for them to unregister.
func (s *Server) CancelAllActiveTransfers(wait time.Duration) {
	s.cancelAllActiveTransfers(wait)
}

func (s *Server) cancelAllActiveTransfers(wait time.Duration) {
	if s.activeDriveTransferCount("vault") == 0 && s.activeDriveTransferCount("normal") == 0 {
		return
	}
	s.cancelDriveTransfers("vault")
	s.cancelDriveTransfers("normal")
	deadline := time.Now().Add(wait)
	for time.Now().Before(deadline) &&
		(s.activeDriveTransferCount("vault") > 0 || s.activeDriveTransferCount("normal") > 0) {
		time.Sleep(25 * time.Millisecond)
	}
}

func (s *Server) flushAndLockVault(ctx context.Context, reason string) {
	s.cancelAllActiveTransfers(800 * time.Millisecond)
	if s.vaultThumbFlush != nil {
		fCtx, fCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		_ = s.vaultThumbFlush(fCtx)
		fCancel()
	}
	pCtx, pCancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	_ = s.persistVaultIfUnlocked(pCtx)
	pCancel()
	if s.vaultHolder != nil && s.vaultHolder.IsUnlocked() {
		s.vaultHolder.Lock(reason)
	} else {
		s.WipeVaultRuntimeState(reason)
	}
}
