# STATE.md — AeroDrive Roadmap & Active Tasks (Max 40 Lines)

**Current Phase:** `v0.9.0-rc40` — Released (`versionCode 59`)
**Active Branch:** `main` (tagged `v0.9.0-rc40`)

## `v0.9.0-rc40` Phase Progress
1. `[x]` **Phase 1 (`3e3712c`)** — Unified `MarkDirty` -> SQLite `dirty_*` + retry backoff, shutdown flush ctx, pre-upload remote check/merge + `IntegrityGate` update, `node_props` pull + full-replace Time Machine restore, thumb `updated_at` bump.
2. `[x]` **Phase 2 (`bd46a21`)** — Eliminated Vault `/tmp` spills & `thumbCache` post-lock race, set `no-store, private` on Vault streams, synced rotated `vault_header.json` + paginated `#Vault-VFS-Backups`, shared `config.AtomicWriteFile`, persisted Vault lockout & fail-closed Linux keyring, redacted Vault logs & cleaned up failed setup header.
3. `[x]` **Phase 3 (`46d60d3`)** — Live `COUNT(*)` blob deletion truth, `file_part` symmetry across move/copy/trash/restore, batch ZIP `file_part` exclusion & path dedup + 220-byte UTF-8 filename cap, safe Logout/Reset (`409 SYNC_FLUSH_FAILED` unless `force_discard`), completed offline read-only guards.
4. `[x]` **Phase 4 (`b4abfb7`)** — `WSHub.SendToClient` race & `writePump` leak fixes + progress cap, 2h inline video ticket TTL + refresh, multipart 5m stall watchdog & >1.9 GB ZIP rollback, atomic `reserveDownloadPath` & batch ZIP error reporting, `pcsync` 3-worker pool + shutdown ctx + in-place edits, `local_state.db` v1 DDL + pre-migration `.bak` + independent startup cleanup contexts & looped delete drain.
5. `[x]` **Phase 5** — Deferred desktop engine start into `OnStartup` (after `SingleInstanceLock`), wired `WriteHooks.PersistVault`, fixed FUSE `Rename`/`Rmdir`/`Setattr`/`Create` + 25 MB edit cap, atomic `.aeroconfig` import & runtime hot-reload (`pool.SetMode`), optional scoped `?ticket=` on `buildStreamUrl`/`buildThumbUrl`.
6. `[x]` **Phase 6 (`b65e6e4`)** — Blocked Android Back on 24-word recovery screen (`VaultSetupWizard.tsx`), added API < 29 chunked download streaming fallback (`SafDownloadHelper.kt`, `SafTransferPlugin.kt`, `download.ts`), fixed `SafFolderHelper.kt` null-stream multipart framing & `readTimeout = 0`, kept `AeroDriveService` alive during `paused`/`waiting_network` (`App.tsx`), subtracted `navigationBars` from `ime` inset (`MainActivity.java`).
7. `[x]` **Phase 7 (`7f5f096`)** — Fixed cancel+clear upload guard & browser subfolder `created.node.id` (`uploadRunner.ts`, `useTransferStore.ts`), evicted off-screen PDF canvases/text layers (`PdfPageCanvas.tsx`), extracted app-level `useVaultAutoLock` hook & paused-transfer guard (`useVaultAutoLock.ts`, `VaultTopBanner.tsx`, `useVaultStore.ts`, `App.tsx`), fixed category selection clearing, >500-item silent refresh & `fetchStats` race (`VirtualFileGrid.tsx`, `useDriveStore.ts`), diff-only Settings PATCH, `UploadDecisionModal` busy guard & `PcSyncSection` status check.
8. `[x]` **Phase 8 (`e71666b`)** — Added `role="dialog"` + focus restore + capture-phase key isolation on `MediaPlayerModal`, guarded `MoveFolderModal` global `Enter` & card `onKeyDown`, wired `playerDrive` for Vault Trash previews + `busy`/`try/catch` on `emptyVaultTrash`, added `CommandPalette` ARIA + view switch, refreshed drive after repack in `FileActionMenu`, darkened light accents for WCAG AA, `44px` mobile touch targets on `TrashItemCard`, sync error pill & plain-English copy (`TransferDrawer`, `TopCommandBar`, `TrashAndRepackView`).
9. `[x]` **Phase 9 (`1bc3fd3`)** — Fixed `release.yml` pre-release `grep --`, fail-fast Android keystore check, pinned `appimagetool` 1.9.0 w/ SHA-256 & checksum snippets; fail-closed updater checksum + aligned Linux `amd64` URLs (`routes_update.go`, `README.md`, `DownloadHub.tsx`); added `desktop-and-website` CI job; docs/website truth (`Go 1.26+`/`Java 21`, `6-Topic Supergroup`, accurate RAM-first notice); added `rc40_regression.test.ts` (WCAG AA + cancel/clear).
10. `[x]` **Phase 10** — Bumped all 6 manifests + Windows NSIS to `0.9.0-rc40` (`versionCode 59`), verified parity, line caps, frontend checks, tagged `v0.9.0-rc40` (pre-release) and pushed to `origin`.

## `v0.9.0-rc39` Red-Team Cleanup (7 of 7)
1. `[x]` **Phase 1 (`b789217`)** — Keyring fail-closed, Argon2id rate limit, durable atomic writes, Vault lock persist guard & stream-ticket epoch revocation.
2. `[x]` **Phase 2 (`b1db65f`)** — Vault thumb `waiters` race fix, binary checks & sem order, `StreamChunkCache.vaultGen`, image bomb cap, EXIF `2/4/5/7`, batch ZIP abort.
3. `[x]` **Phase 3 (`11897ec`)** — Channel wipe fix, multipart copy isolation, `zip_volume` guard, `node_props` snapshot fidelity, full rebuild pagination/ZIP/cascade, FUSE hardening.
4. `[x]` **Phase 4 (`a225cdc`)** — Android resumable `206` downloads, UTF-8 upload headers & 5m timeout, Capacitor 8 `android.R.id.content` IME inset coordination.
5. `[x]` **Phase 5 (`2dcb4ea`)** — Vault Blob-URL wipe, WS duplicate guard, scrollable `VaultUnlockGate`, `max-h-[96%]` modals, lazy `CommandPalette`, `360px`/IME/`VideoPlayer` polish.
6. `[x]` **Phase 6 (`a452f12`)** — Hardened `release.yml` (`verify` job, `apksigner verify`, `--clobber`), real `vaultPassword.ts` & `ws.ts` tests, `SECURITY.md`, docs/fallback truth alignment.
7. `[x]` **Phase 7** — Bumped all 6 manifests to `0.9.0-rc39` (`versionCode 58`), passed full verification gates, tagged `v0.9.0-rc39`.

## Recent Completed Releases
- **`v0.9.0-rc38` (`db135ff`, `vc 57`)** — Self-indexed `ATP1` thumbnail packs, rebuild re-linking, zero-disk Vault fallback, single-fetch ADVC header & `448 KB` streaming.
- **`v0.9.0-rc37` (`e2a56dc`, `vc 56`)** — `VaultUnlockGate` status sync & auto-pull header, `preload="metadata"` live chunk streaming.
- **`v0.9.0-rc36` (`c641d87`, `vc 55`)** — Multi-part `file_part` VFS layer, `ReadNodeRangeDB` auto-merge, `>1.9 GB` auto-split upload, live transfer ETA.
- **`v0.9.0-rc35` (`bed883d`, `vc 54`)** — 6th `#Vault-Thumbnails` topic, RAM-only ADVC Vault thumbs, `mkdir_tree` chunking, lazy `pdfjs-dist` fallback.
- **`v0.9.0-rc34` (`1b01516`, `vc 53`)** — 4-thread parallel `gotd` uploader, ADVC header cache, streamed thumb fallback, multi-folder drag-and-drop.
- **`v0.9.0-rc33` (`b37c38c`, `vc 52`)** — Vault permanent-delete blob cleanup, `mkdir`-first folder rebuild, Vault Trash UI.
- **`v0.9.0-rc32` (`85de8c8`, `vc 51`)** — Transfer-safe Vault lock + blur-lock hotfix, 5-topic split, Time-Machine snapshot picker.

## Next Step
- Monitor GitHub Actions `release.yml` run for `v0.9.0-rc40` (pre-release).
