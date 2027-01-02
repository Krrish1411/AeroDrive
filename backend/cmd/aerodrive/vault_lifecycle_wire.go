package main

import (
	"context"
	"log"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/api"
	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/tg"
)

func wireVaultBeforeLock(vaultHolder *crypto.VaultKeyHolder, getSrv func() *api.Server) {
	vaultHolder.SetOnBeforeLock(func(reason string) {
		if reason == "manual" || reason == "manual_flushed" || reason == "force_discard" {
			return
		}
		if srv := getSrv(); srv != nil {
			if err := srv.FlushVaultBeforeLock(context.Background()); err != nil {
				log.Printf("aerodrive: pre-lock vault flush (%s) failed: %v", reason, err)
			}
		}
	})
}

func handleSessionExpired(
	vaultHolder *crypto.VaultKeyHolder,
	getSrv func() *api.Server,
	getUserClient func() *tg.UserClient,
	authMgr *tg.AuthManager,
) {
	if srv := getSrv(); srv != nil {
		srv.CancelAllActiveTransfers(800 * time.Millisecond)
	}
	if vaultHolder != nil && vaultHolder.IsUnlocked() {
		vaultHolder.Lock("session_expired")
	} else if srv := getSrv(); srv != nil {
		srv.WipeVaultRuntimeState("session_expired")
	}
	if uc := getUserClient(); uc != nil {
		uc.Reset()
	}
	_ = authMgr.LogoutLocal()
	if srv := getSrv(); srv != nil {
		srv.BumpAuthEpoch()
		srv.Hub().Broadcast("auth.session_expired", map[string]any{"reason": "AUTH_KEY_UNREGISTERED"})
	}
}
