# CHANGELOG.md — AeroDrive Rolling Log (Keep Last 25 Entries)

> Prepend newest entries at the top (1–2 lines each). Automatically prune entries beyond #25.

4. **2026-12-19 | `T1.2`** — Added pure-Go OS-encrypted Secret Store (`backend/internal/secrets/{store,machine_key_{linux,windows,android},aeroconfig,store_test}.go`): AES-256-GCM atomic `secrets.enc`, Argon2id `.aeroconfig` stripping sessions; 5/5 tests pass (`-race`) + `GOOS=windows go vet`.
3. **2026-12-19 | `T1.1`** — Scaffolded `backend/` (`go.mod`, `internal/config/{paths,config,config_test}.go`, `cmd/aerodrive/main.go`), updated `.gitignore`, aligned `memory/PROJECT_MAP.md` to `backend/` + `frontend/`, installed Go `1.27.5`, and verified all config tests green (`-race`).
2. **2026-12-19 | `ARCH-v2`** — Upgraded blueprint & memory pack to v2: isolated encrypted `:memory:` `vault_vfs.db`, `VACUUM`+Zstd compression, per-worker MTProto ref cache, 3 zero-SSD upload intakes, `> 20` auto-ZIP, local-only bot tokens (QR/`.aeroconfig`), client-assisted video/PDF thumbs, Pure-Go Linux `go-fuse/v2`, smart conditional AppImage GPU guard, interrupted download resume, `.srt`/Resume/VLC fallback, and Offline Read-Only mode.
1. **2026-12-19 | `SETUP`** — Locked initial **AeroDrive** architecture (`BLUEPRINT.md`), non-coder guide, `AGENTS.md`, and complete AI memory pack.
