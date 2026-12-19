# FEATURES_DONE.md — AeroDrive Verified Completed Features

> Append verified user-facing features here after tests pass. Do NOT read this file on routine tasks unless auditing release scope.

- **`T1.1` — Backend Scaffold & Structured Configuration:** Pure-Go `backend/` module (`github.com/krrish1411/aerodrive/backend`), OS-appropriate `0700` data directories (`--data-dir` override for Android/tests), platform-aware `AppConfig` with safe clamping (`RAMCapMB`, `MountInPlaceCapMB`, `SplitSizeBytes`), atomic `0600` `config.json` load/save, and CLI entrypoint applying `debug.SetMemoryLimit`. Verified with `go vet ./... && go test -v -race ./internal/config/...` (5/5 passing).
- **`T1.2` — OS-Encrypted Secret Store & `.aeroconfig`:** Pure-Go `backend/internal/secrets` with AES-256-GCM atomic `secrets.enc` (`0600`, non-destructive corrupt-store error), Linux HKDF-SHA256 / Windows DPAPI (`crypt32.dll`, zero CGO) / Android Keystore wrapping keys, and Argon2id + AES-256-GCM `.aeroconfig` export/import that strictly strips `user_session_blob` and `bot_sessions`. Verified with `go vet ./... && go test -v -race ./internal/secrets/...` (5/5 passing) and `GOOS=windows go vet ./...`.
