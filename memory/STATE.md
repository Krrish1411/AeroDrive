# STATE.md — AeroDrive Roadmap & Active Tasks (Max 40 Lines)

**Current Phase:** Beta Release Ready (`v0.9.0-rc10`)
**Active Branch:** `main` (Android `versionCode 29`)

## Phase Roadmap
- **Phase 1 — Foundation, Dual VFS & Telegram Core:** `[x]` `backend/` + `frontend/`, OS-encrypted secrets, Dual SQLite (`normal_vfs.db` WAL + `vault_vfs.db` `.vdb`/`:memory:` + Zstd), local HTTP/WS server.
- **Phase 2 — MTProto & Workers:** `[x]` `gotd/td` OTP/2FA/QR login, Supergroup 4-Topic bootstrap, Bot Pool, per-worker ref cache, `FLOOD_WAIT` limiter.
- **Phase 3 — RAM Ring Pipeline, `.zip`/Split & Vault:** `[x]` `512 KB` `sync.Pool`, 3 upload intakes, `> 20` auto-ZIP, 1.9 GB split/join, RAM Master Key + `memzero`, Argon2id + BIP-39, 64 KB AES-256-GCM `.vault`.
- **Phase 4 — Thumbnails & Sync:** `[x]` `.atp`/`.vatp` Thumbnail Packs, `VACUUM`+Zstd 10s/30s Delta+Snapshot sync, Conflict Diff modal, 30d Trash + Repack %.
- **Phase 5 — UI, Media & Vault UX:** `[x]` Virtualized 10k+ `frontend/`, Offline Read-Only mode, Rich Video/PDF/Image player, local QR/`.aeroconfig` transfer.
- **Phase 6 — PC Sync & Android:** `[x]` `fsnotify` sync, Linux Pure-Go `hanwen/go-fuse/v2` + Windows WinFsp probe, Capacitor + `libaerodrive.so`, `BIOMETRIC_STRONG`, SAF sync.
- **Phase 7 — CI/CD & Beta Release:** `[x]` Smart AppImage GPU wrapper, GitHub Actions CI (`.deb`, `.rpm`, Arch, `AppImage`, Windows, signed APK).

## `v0.9.0-rc10` Beta Hardening Checklist
1. `[x]` **Phase 1 — Core Fixes, CI & Memory Sync:** Vault 10-char/complexity password rules, Settings dirty-state & boot Vault status, debounced search, WinFsp button guard, Linux blur guard, CI `npm test`, ZIP copy honesty, memory sync, removed `FIX_VERIFICATION_REPORT.md`.
2. `[x]` **Phase 2 — Feature Wiring:** Wired `BotPoolSection` (collapsible + `Test` button), Android `VaultBiometric` (`BIOMETRIC_STRONG` unlock/opt-in/wipe), WS `transfer.dir_summary`, removed orphaned `MobileCategoryBar.tsx`, documented deferred `v0.10-beta` modules.
3. `[x]` **Phase 3 — Version Bump & Beta Release:** Non-coder copy overhaul, `my.telegram.org` Copy URL + troubleshooting, actionable `EmptyFolderState`, Vitest regression suite, bumped to `v0.9.0-rc10` (`versionCode 29`).

## Recent Milestones
- `[x] v0.9.0-rc10` — Core fixes, BotPool UI, Android `BIOMETRIC_STRONG`, WS `transfer.dir_summary`, non-coder UX, Vitest coverage (`versionCode 29`).
- `[x] v0.9.0-rc9` (`89d38d8`) — Fixed local dir ZIP SQLite commit with real offsets, scoped stream tickets per node, Linux WebKitGTK Cinema Poster Card.
