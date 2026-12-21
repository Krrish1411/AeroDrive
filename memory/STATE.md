# STATE.md — AeroDrive Roadmap & Active Tasks (Max 40 Lines)

**Current Phase:** Native Desktop, Universal APK & 2FA Fix Complete (`v0.9.0-rc1`)
**Active Branch:** `main` (`T1.1`–`T7.4`, `RELEASE-UX`, `ANDROID-BUILD-FIX`, `NATIVE-DESKTOP` green)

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
8. `[x] T7.4` — 10-gate pre-release QA audit green (added `woff2Only()` in `vite.config.ts` to drop legacy `.woff`).
9. `[x] P7-RELEASE-FIX` — Android JSON handshake, SAF Vault query params, Capacitor 8 Gradle project + `androidBridge.ts`, static UI + `cmd/aerodrive-desktop`, live `GotdAuthBackend`, FUSE VFS root + `/mount/{enable,disable}`, `release.yml`/`ci.yml` fixes + `aerodrive.png` icon.
10. `[x] P7-100-POLISH` — JDK 21 Android CI/Gradle, FUSE `node_type` fix + `fuse_file_linux.go` (`FOPEN_DIRECT_IO` on Vault), live `GotdBlobStore` (`gotd_blobs.go`/`gotd_refs.go`), `NewFolderModal.tsx`, and `routes_static_test.go`.
11. `[x] RELEASE-UX` — Auto `--prerelease`/`--latest` + tailored Linux release notes, `GET /api/v1/system/update-check` (`routes_update.go`), `UpdateAvailableModal.tsx`, `AppNoticeModal.tsx`, `UpdateAndNoticeSection.tsx`, `bootChecks.ts`.
12. `[x] NATIVE-DESKTOP` — 2FA `errors.Is` + friendly MTProto errors, native Wails v2 `desktop/` shell, Windows NSIS `setup.exe`, Universal Android APK (`arm64-v8a` + NDK `armeabi-v7a`), 32-bit `mount_stub.go` guard.
13. `[x] GRAPHIFY` — Installed `graphify 0.9.132`, generated `graphify-out/` (1687 nodes, 5264 edges), updated `AGENTS.md` graph-first rules, fixed `StorageChannelModal` refetch loop & boot `?local=true`.
14. `[ ] RELEASE` — Retag `v0.9.0-rc1` (or bump to `v0.9.0-rc2` / `v1.0.0`) to publish latest builds.
