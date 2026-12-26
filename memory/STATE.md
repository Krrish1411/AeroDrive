# STATE.md — AeroDrive Roadmap & Active Tasks (Max 40 Lines)

**Current Phase:** Beta Release Ready (`v0.9.0-rc12`)
**Active Branch:** `main` (Android `versionCode 31`)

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

## `v0.9.0-rc12` Phase 1 (Completed Locally — Pending Phase 2 & 3)
1. `[x]` **1.1 Updater Semver & Notes:** Numeric prerelease comparison (`rc11 > rc9`), subshell-safe update cmd (no `trap`), parsed release notes (`UpdateAvailableModal.tsx`).
2. `[x]` **1.2 Dedup & Auto-Rename:** `vfs.UniqueChildName` wired across create/upload/move/copy + `POST /api/v1/transfers/check-dedup`.
3. `[x]` **1.3 Clean Bundles & FUSE:** Dropped `.zip` suffix, nested real subfolders inside `zip_folder`, sanitized Linux FUSE entries + test, removed `Virtual ZIP Folder` badge.
4. `[x]` **1.4 Live Offline Mode:** `StartNetMonitor` in `main.go` + `network.status` WS + browser `online`/`offline` listeners.
5. `[x]` **1.5 Streaming & Batch Downloads:** Live `transfer.progress` in `routes_download.go` + `POST /api/v1/transfers/download-batch` (`zip`/`individual`) + `DownloadChoiceModal.tsx`.
6. `[x]` **1.6 Real PC Sync & Re-Pack:** `pcsync.SyncUploader` wired in `main.go`, `sync_mode`, `POST /api/v1/pcsync/repack`, UI controls in `PcSyncSection.tsx`.
7. `[x]` **1.7 Bot Provisioner & `.aeroconfig`:** `tg.HTTPBotProvisioner` wired in `main.go`, Beta badge, 8-char passphrase check + Download `.aeroconfig` button in `QrConfigTransferModal.tsx`.

## `v0.9.0-rc12` Phase 2 (Completed Locally — Pending Phase 3)
1. `[x]` **2.1 Zero-Freeze Linux Video:** Bypassed WebKitGTK `<video>` seek in `clientThumb.ts`; added non-blocking 3s `ExtractVideoThumbFFmpeg` (`thumbs/video_thumb.go`) wired into local-dir uploads.
2. `[x]` **2.2 11 MB+ Image Previews:** Max-4 semaphore + 12s timeout + 25 MB fallback cap in `routes_thumbs.go`; `resizeWidth` decoding for >8 MB images; `clearAuthedMediaCache` helper in `useAuthedMediaUrl.ts`.
3. `[x]` **2.3 Modern Image Lightbox:** 300ms post-pinch guard, 16px double-tap drift tolerance (`1x ↔ 2.5x`), live `swipeX` drag offset, `isTicketReady` error guard, PC zoom bar + wheel zoom + drag pan.
4. `[x]` **2.4 Fit-to-Width PDF Viewer:** Dynamic `ResizeObserver` Fit-to-Width + DPR crispness, lazy `IntersectionObserver` `PdfPageCanvas.tsx`, page jump, zoom `+/-`/`Fit`, dark-mode Invert.
5. `[x]` **2.5 Video HUD & Transfer Controls:** Double-tap ±10s skip badge, Picture-in-Picture button, split `videoSupport.ts`, and Pause/Resume/Cancel controls (`useTransferStore.ts`, `TransferRow.tsx`, `TransferDrawer.tsx`, `uploadRunner.ts`).

## Recent Milestones
- `[x] v0.9.0-rc12 (phase 2)` — Zero-freeze Linux video upload, 11 MB+ thumbs, modern lightbox/PDF/video engine & transfer controls.
- `[x] v0.9.0-rc12 (phase 1)` — Updater semver, pre-dedup, auto-rename, FUSE zip mount, live offline probe, streaming/batch downloads, PC sync uploader & `.aeroconfig` export.
