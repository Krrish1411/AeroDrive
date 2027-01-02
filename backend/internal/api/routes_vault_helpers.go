package api

import (
	"context"
	"log"
	"net/http"
	"os"

	"github.com/krrish1411/aerodrive/backend/internal/crypto"
)

func (s *Server) spawnBG(fn func(ctx context.Context)) {
	ctx := s.baseCtx
	if ctx == nil {
		ctx = context.Background()
	}
	s.bgWG.Add(1)
	go func() {
		defer s.bgWG.Done()
		fn(ctx)
	}()
}

// commitNewVault writes the new Vault header atomically, unlocks the holder & DB, and persists vault_vfs.vdb.
// On failure it rolls back header/key/DB state and returns a sanitized HTTP status + error code + message.
func (s *Server) commitNewVault(ctx context.Context, hdr crypto.VaultHeader, mk []byte) (int, string, string) {
	hdrPath := s.vaultHeaderPath()
	if err := writeVaultHeaderAtomic(hdrPath, hdr); err != nil {
		log.Printf("aerodrive: vault header write failed: %v", err)
		return http.StatusInternalServerError, "VAULT_HEADER_WRITE_FAILED", "Failed to save Vault header."
	}
	if err := s.vaultHolder.Unlock(mk); err != nil {
		_ = os.Remove(hdrPath)
		log.Printf("aerodrive: vault holder unlock failed: %v", err)
		return http.StatusInternalServerError, "VAULT_UNLOCK_FAILED", "Failed to initialize Vault session."
	}
	if err := s.vaultDB.Unlock(ctx, mk); err != nil {
		s.vaultHolder.Lock("setup_error")
		_ = os.Remove(hdrPath)
		log.Printf("aerodrive: vault db unlock failed: %v", err)
		return http.StatusInternalServerError, "VAULT_DB_UNLOCK_FAILED", "Failed to open encrypted Vault database."
	}
	if err := s.vaultDB.Persist(ctx, mk); err != nil {
		_ = s.vaultDB.Lock()
		s.vaultHolder.Lock("setup_error")
		_ = os.Remove(hdrPath)
		log.Printf("aerodrive: vault db persist failed: %v", err)
		return http.StatusInternalServerError, "VAULT_DB_PERSIST_FAILED", "Failed to persist encrypted Vault database."
	}
	s.BumpVaultEpoch()
	s.markDriveDirty("vault")
	return 0, "", ""
}
