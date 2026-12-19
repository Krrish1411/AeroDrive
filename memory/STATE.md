# STATE.md — AeroDrive Roadmap & Active Tasks (Max 40 Lines)

**Current Phase:** Phase 7 — CI/CD Matrix & 10-Gate QA Release (`T7.3` done)
**Active Branch:** `main` (`T1.1`–`T7.3`, `P2-FIX`–`P5-FIX`, `PRE-P6` complete & verified green)

## Phase Roadmap
- **Phase 1 — Foundation, Dual VFS & Telegram Core:** Repo scaffold (`backend/` + `frontend/`), OS-encrypted secrets, Dual SQLite (`normal_vfs.db` WAL + `vault_vfs.db` `.vdb`/`:memory:` + Zstd), local HTTP/WS server.
- **Phase 2 — MTProto & Workers:** `gotd/td` OTP/2FA/QR login, Supergroup 4-Topic bootstrap, Bot Pool, per-worker ref cache, `FLOOD_WAIT` limiter.
- **Phase 3 — RAM Ring Pipeline, `.zip`/Split & Vault:** `512 KB` `sync.Pool`, 3 upload intakes, `> 20` auto-ZIP, 1.9 GB split/join, RAM Master Key + `memzero`, Argon2id + BIP-39, 64 KB AES-256-GCM `.vault`.
- **Phase 4 — Thumbnails & Sync:** `.atp`/`.vatp` Thumbnail Packs, `VACUUM`+Zstd 10s/30s Delta+Snapshot sync, Conflict Diff modal, 30d Trash + Repack %.
- **Phase 5 — UI, Media & Vault UX:** Virtualized 10k+ `frontend/`, Offline Read-Only mode, Rich Video (+SRT/Resume/VLC fallback)/PDF/Image player, local QR/`.aeroconfig` transfer.
- **Phase 6 — PC Sync & Android:** `fsnotify` sync, Linux Pure-Go `hanwen/go-fuse/v2` + Windows dynamic WinFsp mount, Capacitor + `libaerodrive.so`, `BIOMETRIC_STRONG`, SAF sync.
- **Phase 7 — CI/CD & QA Release:** Smart AppImage GPU wrapper, GitHub Actions CI (`.deb`, `.rpm`, Arch, `AppImage`, Windows, signed APK).

## Exact Next 3 Tasks
1. `[x] T6.1` — Hybrid Native Mount (`IdleFreeingLRUCache` 0 MB idle, 25 MB edit cap/warning, Linux `go-fuse/v2`, WinFsp probe, Android stub, `GET /api/v1/mount/status`).
2. `[x] T6.2` — Desktop shell scaffold (`desktop/wails.json`, `desktop/main.go`, `packaging/linux/AppRun` smart GPU guard, `aerodrive.desktop`).
3. `[x] T6.3` — Capacitor 8 Android shell, `AndroidManifest.xml` (zero storage perms), clean `MainActivity.java`, `AeroDriveService.kt`, `EngineBridgePlugin.kt`.
4. `[x] T6.4` — `VaultBiometricPlugin.kt` (`BIOMETRIC_STRONG`), `SafTransferPlugin.kt`, ProGuard & `keep.xml`.
5. `[x] T7.1` — `.github/workflows/ci.yml` (hygiene, 300-line cap, Go vet/race/build, Node 22 npm ci/tsc/eslint/build/asset audit).
6. `[x] T7.2` — `.github/workflows/release.yml` + `packaging/linux/nfpm.yaml` (Linux `.deb`/`.rpm`/Arch/`AppImage`, Windows ZIP, signed Android APK, single `publish-release` job).
7. `[x] T7.3` — `.github/workflows/cleanup-runs.yml`, `scripts/check-version-parity.sh`, canonical `0.9.0-rc1` version parity.
8. `[ ] T7.4` — 10-gate pre-release QA audit.
