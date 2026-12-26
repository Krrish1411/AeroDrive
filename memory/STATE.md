# STATE.md — AeroDrive Roadmap & Active Tasks (Max 40 Lines)

**Current Phase:** Beta Release Ready (`v0.9.0-rc11`)
**Active Branch:** `main` (Android `versionCode 30`)

## Phase Roadmap
- **Phase 1 — Foundation, Dual VFS & Telegram Core:** `[x]` `backend/` + `frontend/`, OS-encrypted secrets, Dual SQLite (`normal_vfs.db` WAL + `vault_vfs.db` `.vdb`/`:memory:` + Zstd), local HTTP/WS server.
- **Phase 2 — MTProto & Workers:** `[x]` `gotd/td` OTP/2FA/QR login, Supergroup 4-Topic bootstrap, Bot Pool, per-worker ref cache, `FLOOD_WAIT` limiter.
- **Phase 3 — RAM Ring Pipeline, `.zip`/Split & Vault:** `[x]` `512 KB` `sync.Pool`, 3 upload intakes, `> 20` auto-ZIP, 1.9 GB split/join, RAM Master Key + `memzero`, Argon2id + BIP-39, 64 KB AES-256-GCM `.vault`.
- **Phase 4 — Thumbnails & Sync:** `[x]` `.atp`/`.vatp` Thumbnail Packs, `VACUUM`+Zstd 10s/30s Delta+Snapshot sync, Conflict Diff modal, 30d Trash + Cleanup.
- **Phase 5 — UI, Media & Vault UX:** `[x]` Virtualized 10k+ `frontend/`, Offline Read-Only mode, Rich Video/PDF/Image player, local QR/`.aeroconfig` transfer.
- **Phase 6 — PC Sync & Android:** `[x]` `fsnotify` sync UI (`PcSyncSection`), Linux Pure-Go `hanwen/go-fuse/v2` + WinFsp probe, Capacitor + `libaerodrive.so`, `BIOMETRIC_STRONG`, `SafTransfer.downloadToMediaStore`.
- **Phase 7 — CI/CD & Beta Release:** `[x]` Smart AppImage GPU wrapper, GitHub Actions CI (`.deb`, `.rpm`, Arch, `AppImage`, Windows, signed APK).

## `v0.9.0-rc11` Road to 100/100 Checklist
1. `[x]` **Phase 1 — Downloads, `ref_count` & Settings Reset:** Native Wails/Android MediaStore downloads (`download.ts`), checked `ref_count` error (`routes_transfers_dir_helpers.go`), Settings `Reset`/revert (`SettingsView.tsx`), ZIP temp-file invariant note (`DO_NOT_BREAK.md`).
2. `[x]` **Phase 2 — Zero Dead Routes:** Wired `PcSyncSection.tsx`, WS `pcsync.file_ready`, and `Verify Channel` (`GET /api/v1/storage/verify`).
3. `[x]` **Phase 3 — Non-Coder Copy & Vitest:** Removed remaining `BLAKE3`/`VFS`/`Repack` jargon across 7 UI files; added `ws_and_api.test.ts`.
4. `[x]` **Phase 4 — AI Memory & Beta Bump:** Added `memory/FAILED_ATTEMPTS.md`, synced memory pack, bumped to `v0.9.0-rc11` (`versionCode 30`).

## Recent Milestones
- `[x] v0.9.0-rc11` — Native downloads, checked `ref_count`, `PcSyncSection`, `Verify Channel`, plain-English copy, `ws_and_api.test.ts`, `FAILED_ATTEMPTS.md` (`versionCode 30`).
- `[x] v0.9.0-rc10` (`084706e`) — Core fixes, BotPool UI, Android `BIOMETRIC_STRONG`, WS `transfer.dir_summary`, non-coder UX, Vitest coverage (`versionCode 29`).
