# STATE.md — AeroDrive Roadmap & Active Tasks (Max 40 Lines)

**Current Phase:** Phase 1 — Foundation, OS-Encrypted Secrets, Dual VFS & Local API
**Active Branch:** `main` (`T1.1`–`T1.4` complete & verified with Go `1.27.5`, ready for `T1.5`)

## Phase Roadmap
- **Phase 1 — Foundation, Dual VFS & Telegram Core:** Repo scaffold (`backend/` + `frontend/`), OS-encrypted secrets, Dual SQLite (`normal_vfs.db` WAL + `vault_vfs.db` `.vdb`/`:memory:` + Zstd), local HTTP/WS server.
- **Phase 2 — MTProto & Workers:** `gotd/td` OTP/2FA/QR login, Supergroup 4-Topic bootstrap, Bot Pool, per-worker ref cache, `FLOOD_WAIT` limiter.
- **Phase 3 — RAM Ring Pipeline, `.zip`/Split & Vault:** `512 KB` `sync.Pool`, 3 upload intakes, `> 20` auto-ZIP, 1.9 GB split/join, RAM Master Key + `memzero`, Argon2id + BIP-39, 64 KB AES-256-GCM `.vault`.
- **Phase 4 — Thumbnails & Sync:** `.atp`/`.vatp` Thumbnail Packs, `VACUUM`+Zstd 10s/30s Delta+Snapshot sync, Conflict Diff modal, 30d Trash + Repack %.
- **Phase 5 — UI, Media & Vault UX:** Virtualized 10k+ `frontend/`, Offline Read-Only mode, Rich Video (+SRT/Resume/VLC fallback)/PDF/Image player, local QR/`.aeroconfig` transfer.
- **Phase 6 — PC Sync & Android:** `fsnotify` sync, Linux Pure-Go `hanwen/go-fuse/v2` + Windows dynamic WinFsp mount, Capacitor + `libaerodrive.so`, `BIOMETRIC_STRONG`, SAF sync.
- **Phase 7 — CI/CD & QA Release:** Smart AppImage GPU wrapper, GitHub Actions CI (`.deb`, `.rpm`, Arch, `AppImage`, Windows, signed APK).

## Exact Next 3 Tasks
1. `[x] T1.3` — Dual SQLite VFS (`normal_vfs.db` WAL + encrypted `:memory:` `vault_vfs.db` + Zstd 128 MB cap; 10k query 0.51ms / 3.3ms `-race`, 99.4% Zstd reduction).
2. `[x] T1.4` — VFS repository ops, Trash/`ref_count`, dead-bytes repack ratio, and storage stats (`backend/internal/vfs/repo_*.go`, 6/6 tests pass `-race`).
3. `[ ] T1.5` — Local HTTP/WS server, ephemeral Bearer token, CORS, WSHub (4 Hz throttle), core routes, and graceful shutdown (`backend/internal/api/*`, `cmd/aerodrive/main.go`).
