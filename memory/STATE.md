# STATE.md — AeroDrive Roadmap & Active Tasks (Max 40 Lines)

**Current Phase:** Phase 3 Complete ✅ — Ready for Phase 4 (Thumbnails, Zstd Delta/Snapshot Sync & Conflict Diff)
**Active Branch:** `main` (`T1.1`–`T3.5` + `P2-FIX` complete & verified with Go `1.27.5` `-race`, `CGO_ENABLED=0`)

## Phase Roadmap
- **Phase 1 — Foundation, Dual VFS & Telegram Core:** Repo scaffold (`backend/` + `frontend/`), OS-encrypted secrets, Dual SQLite (`normal_vfs.db` WAL + `vault_vfs.db` `.vdb`/`:memory:` + Zstd), local HTTP/WS server.
- **Phase 2 — MTProto & Workers:** `gotd/td` OTP/2FA/QR login, Supergroup 4-Topic bootstrap, Bot Pool, per-worker ref cache, `FLOOD_WAIT` limiter.
- **Phase 3 — RAM Ring Pipeline, `.zip`/Split & Vault:** `512 KB` `sync.Pool`, 3 upload intakes, `> 20` auto-ZIP, 1.9 GB split/join, RAM Master Key + `memzero`, Argon2id + BIP-39, 64 KB AES-256-GCM `.vault`.
- **Phase 4 — Thumbnails & Sync:** `.atp`/`.vatp` Thumbnail Packs, `VACUUM`+Zstd 10s/30s Delta+Snapshot sync, Conflict Diff modal, 30d Trash + Repack %.
- **Phase 5 — UI, Media & Vault UX:** Virtualized 10k+ `frontend/`, Offline Read-Only mode, Rich Video (+SRT/Resume/VLC fallback)/PDF/Image player, local QR/`.aeroconfig` transfer.
- **Phase 6 — PC Sync & Android:** `fsnotify` sync, Linux Pure-Go `hanwen/go-fuse/v2` + Windows dynamic WinFsp mount, Capacitor + `libaerodrive.so`, `BIOMETRIC_STRONG`, SAF sync.
- **Phase 7 — CI/CD & QA Release:** Smart AppImage GPU wrapper, GitHub Actions CI (`.deb`, `.rpm`, Arch, `AppImage`, Windows, signed APK).

## Exact Next 3 Tasks
1. `[x] P2-FIX` — Phase 1 & 2 audit fixes (strict URL loopback CORS, empty ZIP volume delete, QR `baseCtx` lifecycle, 10-bot cap, nil-provisioner guard, `main.go` manager wiring).
2. `[x] T3.5` — Phase 3 complete (`T3.1`–`T3.5`: RAM pool, ADVC v2 crypto, live ZIP splitter, resumable download/range stream, repack worker).
3. `[ ] T4.1` — Thumbnail Packs (`.atp`/`.vatp`), Pure-Go image resize & local LRU cache.
