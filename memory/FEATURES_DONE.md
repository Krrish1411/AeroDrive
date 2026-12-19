# FEATURES_DONE.md — AeroDrive Verified Completed Features

> Append verified user-facing features here after tests pass. Do NOT read this file on routine tasks unless auditing release scope.

- **`T1.1` — Backend Scaffold & Structured Configuration:** Pure-Go `backend/` module (`github.com/krrish1411/aerodrive/backend`), OS-appropriate `0700` data directories (`--data-dir` override for Android/tests), platform-aware `AppConfig` with safe clamping (`RAMCapMB`, `MountInPlaceCapMB`, `SplitSizeBytes`), atomic `0600` `config.json` load/save, and CLI entrypoint applying `debug.SetMemoryLimit`. Verified with `go vet ./... && go test -v -race ./internal/config/...` (5/5 passing).
