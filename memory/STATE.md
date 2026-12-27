# STATE.md — AeroDrive Roadmap & Active Tasks (Max 40 Lines)

**Current Phase:** Beta Release Ready (`v0.9.0-rc13`)
**Active Branch:** `main` (Android `versionCode 32`, pushed at `9850947`; tag not pushed yet)

## Phase Roadmap
- **Phase 1 — Foundation, Dual VFS & Telegram Core:** `[x]` `backend/` + `frontend/`, OS-encrypted secrets, Dual SQLite (`normal_vfs.db` WAL + `vault_vfs.db` `.vdb`/`:memory:` + Zstd), local HTTP/WS server.
- **Phase 2 — MTProto & Workers:** `[x]` `gotd/td` OTP/2FA/QR login, Supergroup 4-Topic bootstrap, Bot Pool, per-worker ref cache, `FLOOD_WAIT` limiter.
- **Phase 3 — RAM Ring Pipeline, `.zip`/Split & Vault:** `[x]` `512 KB` `sync.Pool`, 3 upload intakes, `> 20` auto-ZIP, 1.9 GB split/join, RAM Master Key + `memzero`, Argon2id + BIP-39, 64 KB AES-256-GCM `.vault`.
- **Phase 4 — Thumbnails & Sync:** `[x]` `.atp`/`.vatp` Thumbnail Packs, `VACUUM`+Zstd Delta+Snapshot sync, Conflict Diff modal, 30d Trash + Cleanup.
- **Phase 5 — UI, Media & Vault UX:** `[x]` Virtualized 10k+ `frontend/`, Offline Read-Only mode, Rich Video/PDF/Image player, local QR/`.aeroconfig` transfer.
- **Phase 6 — PC Sync & Android:** `[x]` `fsnotify` sync UI (`PcSyncSection`), Linux Pure-Go `hanwen/go-fuse/v2` + WinFsp probe, Capacitor + `libaerodrive.so`, `BIOMETRIC_STRONG`, `SafTransfer.downloadToMediaStore`.
- **Phase 7 — CI/CD & Beta Release:** `[x]` Smart AppImage GPU wrapper, GitHub Actions CI (`.deb`, `.rpm`, Arch, `AppImage`, Windows, signed APK).

## `v0.9.0-rc13` Complete Checklist (Pushed to `main`)
1. `[x]` **Phase 1 — Bundles, Sync & Re-Pack:** Clean dir ZIP names + nested subfolders, scoped PC Auto-Sync, all-folder Re-Pack (`POST /api/v1/repack/folder/{nodeId}`), 10m negative thumb cache, Android streaming batch ZIP endpoint.
2. `[x]` **Phase 2 — Media Engine:** Pure-Go JPEG EXIF orientation, `loadedThumbUrls`, unified Lightbox HUD, auth-fetched PDF viewer with per-page retry, removed Linux WebKit player button.
3. `[x]` **Phase 3 — Transfers & Drag-Drop:** Full upfront `queued` visibility, Pause/Resume/Cancel, per-file live Drive refresh, auto-dismiss drawer, Drive-style drag-drop overlay.
4. `[x]` **Phase 4 — Navigation & Touch:** Desktop single-click select / double-click open, hierarchical `MoveFolderModal`, touch-drag fix, 2-line grid filenames.
5. `[x]` **Phase 5 — Polish & Version Bump:** 6-digit OTP, strict 32-char hex API validation, swipeable `AeroToaster`, 3-dots `getBoundingClientRect` anchor, 400ms tooltips, `AeroSelect` PC Sync, `ResponsiveSheet` `RenameModal`, bumped all 6 manifests to `0.9.0-rc13` (`versionCode 32`).
6. `[x]` **Mini Polish Patch (`9850947`):** `--aero-kb-inset` on `ResponsiveSheet`, fixed Android long-press vs touch-drag clash, selectable PDF `TextLayer`, empty-space click-to-deselect, Pause button on `queued` rows, bounded 100 MB `ffmpeg` frame-0 fallback video thumbs for Linux multipart uploads, client-side 32-char hex hash check.

## Recent Milestones
- `[x] v0.9.0-rc13 (polish)` — Committed & pushed to `main` (`9850947`); awaiting user approval to tag `v0.9.0-rc13`.
- `[x] v0.9.0-rc12` — Tagged on `main` (`442815e`) after UI Phases A–C (`shadcn`, `sonner`, `vaul`, `cmdk`, `@number-flow/react`).
- `[x] v0.9.0-rc11` — Tagged on `main` (`versionCode 30`).
