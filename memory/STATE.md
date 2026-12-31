# STATE.md — AeroDrive Roadmap & Active Tasks (Max 40 Lines)

**Current Phase:** `v0.9.0-rc39` Phase 5 Complete (5 of 7 phases committed locally)
**Active Branch:** `main` (target `0.9.0-rc39`)

## `v0.9.0-rc39` In Progress (5 of 7)
1. `[x]` **Phase 1 (`b789217`)** — Security, Crypto & Persistence Hardening: keyring fail-closed (`machine_key_linux.go`), Argon2id serialization + backoff (`routes_vault_guard.go`, `routes_vault.go`, `routes_vault_password.go`), safe Vault lock persist (`handleVaultLock`), durable atomic writes (`store.go`, `routes_vault_guard.go`, `vfs_snapshots.go`), Vault stream-ticket epoch revocation (`routes_stream_ticket.go`, `middleware.go`, `server.go`, `main.go`), static path prefix & `\r` strip (`routes_static.go`, `routes_stream.go`), `rc39_security_test.go`.
2. `[x]` **Phase 2 (`b1db65f`)** — Streaming, Thumbnails & Memory Safety: ref-counted Vault thumb race fix + binary checks + semaphore order (`routes_thumbs_fallback.go`, `routes_thumbs_helpers.go`), `StreamChunkCache` `vaultGen` post-lock guard & `PrefetchAsync` `bool` key cleanup (`stream_cache.go`, `routes_stream.go`), 32 MB / 16384px / 64MP image bomb cap (`encoder.go`), EXIF `2/4/5/7` (`exif_orient.go`), truncated batch ZIP abort (`routes_download_batch_stream.go`), plus 3 unit test files.
3. `[x]` **Phase 3 (`11897ec`)** — VFS Integrity, Multipart Copy, Rebuild & FUSE: removed unconditional reset in `CreateAndProvisionChannel` (`gotd_channels.go`), isolated multipart `part_group_id` copy (`routes_nodes_copy.go`), guarded `zip_volume` deletion (`repo_trash.go`), preserved `node_props` + v2 columns & held `RLock` in `Persist` (`compress.go`, `vault_db.go`), full rebuild pagination + `ZipManifest` + ops tie-breaker/cascade + `caption_codec` shrink + failed thumb delete queue (`vfs_rebuild.go`, `vfs_rebuild_thumbs.go`, `vfs_rebuild_zip.go`, `rebuild_folders.go`, `caption_codec.go`, `thumb_wire*.go`, `routes_vfs_rebuild.go`), FUSE multipart/zero-Vault-temp/`off<0` & SQLite tx/checkpoint (`fuse_file_linux.go`, `fuse_write_handle_linux.go`, `migrations.go`, `normal_db.go`), plus 3 test files.
4. `[x]` **Phase 4 (`a225cdc`)** — Android Native Downloads, UTF-8 Uploads & IME: bounded 8 MB `Range` + `206` chunk loop resetting `retries = 0` (`SafDownloadHelper.kt`), UTF-8 `Content-Disposition` headers + 5m `readTimeout` (`SafFolderHelper.kt`), `android.R.id.content` IME listener delegating `onApplyWindowInsets` (`MainActivity.java`), Android-only native `--aero-kb-inset` ownership (`useKeyboardInset.ts`).
5. `[x]` **Phase 5** — Frontend Vault Memory, `360px` Mobile, Modals & IME: `clearVaultAuthedMediaCache` + displaced URL revoke (`useAuthedMediaUrl.ts`, `useVaultStore.ts`), WS duplicate guard (`ws.ts`), scrollable `VaultUnlockGate` + `44px` targets, `max-h-[96%]` modals (`dialog.tsx`, `ResponsiveSheet.tsx`, `QrConfigTransferModal.tsx`, `CommandPalette.tsx`), lazy `CommandPalette` + `360px` popover & `44px` targets (`TopCommandBar.tsx`), `--bg-surface-elevated`, `isComposing` guards, dropped `@fontsource/inter`, Lucide `<Check />`, `VideoPlayer` polish.

## `v0.9.0-rc38` Complete (3 of 3)
1. `[x]` **Phase 1 (`c0115fd`)** — Self-indexed `ATP1` thumbnail packs (`pack_index.go`, `pack_index_test.go`, `thumb_wire.go`, `thumb_wire_vault.go`), rebuild thumbnail re-linking (`vfs_rebuild_thumbs.go`, `vfs_rebuild.go`), zero-disk Vault fallback hardening (`routes_thumbs_fallback.go`).
2. `[x]` **Phase 2 (`230f294`)** — Android Vault instant progressive streaming (`PrefetchAsync` key copy, `448 KB` block alignment, `private, max-age=0, must-revalidate` in `routes_stream.go`; single-fetch ADVC header in `range_reader.go` + `range_reader_test.go`).
3. `[x]` **Phase 3** — Bumped all 6 manifests to `0.9.0-rc38` (`versionCode 57`), passed full Go/TS/lint/build/300-line/parity gates, tagged `v0.9.0-rc38`.

## `v0.9.0-rc37` Complete (Hotfix)
1. `[x]` **Vault Gate Status Sync** — Refreshed `/api/v1/vault/status` on mount + flipped `initialized: false` on `VAULT_NOT_INITIALIZED` (`VaultUnlockGate.tsx`), reset `initialized: false` on `cache_reset` (`ws.ts`), auto-pulled remote `vault_header.json` in `handleVaultUnlock` (`routes_vault.go`).
2. `[x]` **Android Live Chunk Streaming** — Switched `<video>` to `preload="metadata"` with active-range `onProgress` (`VideoPlayer.tsx`); lowered `maxOpenRangeBytes` to 1 MB, prefetched 1 block ahead, and set `private, no-cache, must-revalidate` on Vault streams (`routes_stream.go`).
3. `[x]` **Release Bump** — Bumped all 6 manifests to `0.9.0-rc37` (`versionCode 56`), passed full verification gate, tagged `v0.9.0-rc37`.

## `v0.9.0-rc36` Complete (5 of 5)
1. `[x]` **Phase 1 (`60bf96d`)** — VFS multi-part layer (`repo_parts.go`, hide `file_part` in `repo_nodes.go`, delete expansion in `repo_trash.go`/`repo_trash_purge.go`, rebuild grouping in `rebuild_apply.go`, `multipart_test.go`).
2. `[x]` **Phase 2 (`265ed0c`)** — Auto-merge multi-part reader (`engine/multipart_reader.go`) + download/stream/batch wiring + cache clear on lock/reset + tests.
3. `[x]` **Phase 3 (`14257e1`)** — Auto-split `>1.9 GB` streaming upload (`api/multipart_upload.go`) across multipart and local file drop routes + rollback cleanup.
4. `[x]` **Phase 4 (`3a5c55a`)** — Vault auto-detect header (`routes_vault.go`), rebuilt video thumb trigger (`FileCard.tsx`), category breadcrumb (`DriveGridHeader.tsx`), live ETA (`TransferRow.tsx`).
5. `[x]` **Phase 5** — Bumped all 6 manifests to `0.9.0-rc36` (`versionCode 55`), passed full Go/TS/lint/build/300-line/parity gates, tagged `v0.9.0-rc36`.

## `v0.9.0-rc35` Complete (5 of 5)
1. `[x]` **Phase 1 (`d9aab62`)** — Added 6th `#Vault-Thumbnails` topic (`bootstrap.go`, `gotd_channels_helpers.go`, `gotd_blobs.go`), RAM-only ADVC-encrypted Vault thumbnail sync (`thumb_wire_vault.go`, `thumb_wire_vault_prune.go`, `thumb_wire.go`, `thumb_prune.go`), PC Vault `ffmpeg` video thumbs (`routes_transfers.go`), flush-before-lock & `WipeVaultMemory` (`routes_vault.go`, `main.go`, `server.go`).
2. `[x]` **Phase 2 (`84a7d05`)** — Added dynamic `ADOP1|` `mkdir_tree` length chunking (`<= 950` chars, `upload_caption.go`, `upload_caption_test.go`), full Vault+Normal local cache reset (`routes_storage.go`), and lowered `maxOpenRangeBytes` to 2 MB (`routes_stream.go`).
3. `[x]` **Phase 3 (`79384f2`)** — Added multi-folder drag-and-drop Individual vs Virtual ZIP modal (`useUiStore.ts`, `UploadDecisionModal.tsx`, `localDirUpload.ts`, `useNativeFileDrop.ts`, `AppModals.tsx`, `App.tsx`).
4. `[x]` **Phase 4 (`6c00bf2`)** — Added lazy frontend `pdfjs-dist` PDF thumbnail fallback (`usePdfThumbFallback.ts`, `FileCard.tsx`, Vault lock cleanup in `useVaultStore.ts`).
5. `[x]` **Phase 5** — Bumped all 6 manifests to `0.9.0-rc35` (`versionCode 54`), passed full Go/TS/lint/build/300-line/parity gates, tagged `v0.9.0-rc35`.

## `v0.9.0-rc34` Complete (6 of 6)
1. `[x]` **Phase 1 (`713af37`)** — Enabled 4-thread 512 KB parallel `gotd` uploader (`gotd_blobs.go`) and reset weekly/sync meta keys on new channel (`gotd_channels.go`).
2. `[x]` **Phase 2 (`8043983`)** — Extracted `advc_decrypt.go` (`DecryptRangeWithHeader`), cached ADVC headers in RAM (`range_reader.go`, cleared on Vault lock), enabled volatile RAM stream cache + 10s `Touch()` (`routes_stream.go`), guarded external player blur-lock (`MediaPlayerModal.tsx`).
3. `[x]` **Phase 3 (`7e7b4da`)** — Streamed video/PDF thumb fallback directly to `0600` temp file with `mediaFallbackSem=1` / `thumbFetchSem=2` (`routes_thumbs_fallback.go`, `routes_thumbs_helpers.go`), hardened Snapchat `ffmpeg` (`video_thumb.go`: `6s`, `-an -sn`, `1s -> 0s -> unseeked`), flushed `.atp` before VFS sync (`sync_wire.go`, `main.go`).
4. `[x]` **Phase 4 (`059b541`)** — Added compact `mkdir_tree` `OpsEvent` batching (`ops_events.go`, `vfs_rebuild.go`, `upload_caption.go`, `routes_transfers_dir.go`, `ops_events_test.go`).
5. `[x]` **Phase 5 (`5d5e9c5`)** — Pinned active `running` transfer #1 top (`TransferDrawer.tsx`), added multi-folder drag-and-drop (`routes_transfers_paths.go`, `useNativeFileDrop.ts`), fixed rapid folder double-click (`FileCard.tsx`).
6. `[x]` **Phase 6** — Bumped all 6 manifests to `0.9.0-rc34` (`versionCode 53`), passed full Go/TS/lint/build/300-line/parity gates, tagged `v0.9.0-rc34`.

## `v0.9.0-rc33` Complete (5 of 5)
1. `[x]` **Phase 1 (`b84b006`)** — Fixed Vault permanent delete Telegram blob cleanup (`repo_trash_purge.go`: handle `vault_volume` individual files) + `TestPermanentDeleteVaultIndividualFileDeletesTelegramBlob` (`repo_trash_wave1_test.go`).
2. `[x]` **Phase 2 (`ba3b4cf`)** — Emitted `mkdir` ops on dir upload (`routes_transfers_dir.go`), added `buildFuseDisplayPath` (`fuse_commit_helpers_linux.go`, `fuse_write_handle_linux.go`), extracted `rebuild_folders.go` with `mkdir`-first seeding + transitive ancestors + deep-12/renamed-folder tests (`rebuild_apply_test.go`).
3. `[x]` **Phase 3 (`5df21fd`)** — Accepted JPEG+WebP client thumbs (`encoder.go`), hardened Android video thumb extraction (`clientThumb.ts`), extracted `routes_thumbs_fallback.go` with PC video/PDF fallback + 15s cooldown, cleared neg-cache on rebuild (`routes_vfs_rebuild.go`), self-healed dedup thumbs (`routes_transfers_commit.go`).
4. `[x]` **Phase 4 (`f0c48a3`)** — Always loaded Normal Trash/Repack (`TrashAndRepackView.tsx`) and added collapsible Encrypted Vault Trash section (`VaultTrashSection.tsx`) with calm locked prompt + **Unlock Vault** button.
5. `[x]` **Phase 5** — Bumped all 6 manifests to `0.9.0-rc33` (`versionCode 52`), passed full Go/TS/line-cap/parity gates, tagged `v0.9.0-rc33`.

## `v0.9.0-rc32` Complete (5 of 5 + Blur-Lock Hotfix)
1. `[x]` **Phase 1 (`96288ff`)** — Upload integrity, empty-hash & live-node dedup hardening, pre-upload `nodeID` captions, leaf-preserving caption clamp, deterministic sibling-folder rebuild.
2. `[x]` **Phase 2 (`b1dae9b`)** — Deleted `.atp` thumbnail pruning (`active_pack_prune.go`, `thumb_prune.go`), on-demand PDF fallback & async thumb re-sync (`routes_thumbs.go`).
3. `[x]` **Phase 3 (`740590c`)** — Vault transfer-safe lock (`409 VAULT_TRANSFER_ACTIVE` / `force_cancel: true`), per-drive transfer registry (`transfer_registry.go`), orphan-blob cancel cleanup, 1-latest `ADOP1|`/`ADOPV1:` compaction (`upload_caption.go`, `routes_nodes_copy.go`), `vault_transfer_test.go`.
4. `[x]` **Phase 4 (`95f1704`)** — Clean 5-topic split (`#Normal-VFS-Backups` / `#Vault-VFS-Backups`, ZERO legacy fallback), Daily/Weekly/Manual naming & independent retention (`snapshot_policy.go`), `FlushManual`, snapshot list/restore APIs (`vfs_snapshots.go`, `routes_vfs_rebuild.go`), empty-DB channel probe (`routes_storage.go`).
5. `[x]` **Phase 5** — Android multi-file `arrayBuffer()` snapshot (`uploadRunner.ts`), Vault hybrid lock modal + `pointermove` reset (`useVaultStore.ts`, `VaultTopBanner.tsx`, `App.tsx`), Time-Machine snapshot picker (`VfsSnapshotPicker.tsx`, `VfsRecoverySection.tsx`), empty-DB rebuild prompt (`EmptyDbRebuildPrompt.tsx`, `StorageChannelModal.tsx`), 6-manifest bump to `0.9.0-rc32` (`vc 51`).

## `v0.9.0-rc31` Audit Patch Complete (3 of 3)
1. `[x]` **Phase 1 (`8a025e6`)** — Repaired `ThumbSyncer` batching via `StageAppendBatch` (`active_pack.go`, `active_pack_test.go`, `thumb_wire.go`), reconstructed full nested ancestor folder chains (`rebuild_apply.go`, `rebuild_apply_test.go`), added Vault upload `Touch()` + `POST /api/v1/vault/touch` + `POST /api/v1/vfs/backup-now` (`routes_transfers.go`, `routes_vault.go`, `routes_vfs_rebuild.go`, `server.go`), and wired `ResetTGClient` on Offline Mode ON (`routes_system.go`, `main.go`).
2. `[x]` **Phase 2 (`2ee64e5`)** — Made `addJob` idempotent (`useTransferStore.ts`) + `DownloadChoiceModal` double-tap guard, fixed tray quit order & second-instance reload (`desktop/main.go`), busted FUSE PDF thumb cache (`FileCard.tsx`, `ws.ts`), streamed Android single-file upload progress (`SafFolderHelper.kt`, `SafTransferPlugin.kt`), synced Vault activity touch + added **Backup Index Now** button (`VaultTopBanner.tsx`, `VfsRecoverySection.tsx`).
3. `[x]` **Phase 3** — Bumped all 6 manifests to `0.9.0-rc31` (`versionCode 50`), passed full gates, tagged `v0.9.0-rc31`.

## `v0.9.0-rc30` Deep Audit Fixes Complete (5 of 5)
1. `[x]` **Phase 1 (`1d263eb`)** — Auth/OTP & transient `406` recovery (`gotd_backend.go`, `auth_flow.go`, `vfs_pull.go`), `ParentPath` caption preservation (`caption_codec.go`), `mkdir` ops events (`ops_events.go`, `routes_nodes.go`), real folder-name rebuild synthesis + untagged doc recovery + 1000-op scan (`rebuild_apply.go`, `vfs_rebuild.go`).
2. `[x]` **Phase 2 (`f8ede2f`)** — Debounced thumb pack batching (`thumb_wire.go`: 3s / 20 items / 256 KB + `FlushNow`), FUSE PDF caption & stale `thumb_blob_id` reset (`fuse_commit_helpers_linux.go`, `fuse_write_handle_linux.go`, `fuse_thumb_wire.go`), queued-before-semaphore downloads (`routes_download_batch_individual.go`), download dedup & cancelled `%` preservation (`useTransferStore.ts`).
3. `[x]` **Phase 3 (`7fde93f`)** — Desktop `OnSecondInstanceLaunch` health probe + sync tray quit (`desktop/main.go`), Linux `Pdeathsig` (`proc_unix.go`), Windows/Linux autostart sync (`autostart.go`, `SettingsDesktopAndShortcuts.tsx`).
4. `[x]` **Phase 4 (`0ef8c5d`)** — Split Normal/Vault rebuild + removed `"VFS v2"` label (`VfsRecoverySection.tsx`), Android breadcrumb auto-scroll/up/ellipsis (`DriveGridHeader.tsx`), Vault activity auto-lock & transfer pause (`VaultTopBanner.tsx`), Copy 24 Words (`VaultSetupWizard.tsx`), 30s background refresh (`ws.ts`).
5. `[x]` **Phase 5** — Bumped all 6 manifests to `0.9.0-rc30` (`versionCode 49`), passed full gates, tagged `v0.9.0-rc30`.

## VFS v2 Wave 4 Complete (3 of 3)
1. `[x]` **Phase 4.1 (`8e4c4c9`)** — Added Zero-VFS Telegram rebuild engine (`vfs/rebuild_apply.go`, `vfs/rebuild_zip_helpers.go`, `vfs/rebuild_apply_test.go`, `tg/vfs_rebuild.go`) supporting Normal + unlocked Vault, ZIP manifest expansion, and chronological ops replay.
2. `[x]` **Phase 4.2 (`460b41c`)** — Added `api/routes_vfs_rebuild.go` (slimmed `server.go`), wired `RebuildFromTG` in `main.go`, created `VfsRecoverySection.tsx` in `SettingsView.tsx`, and added `vfs.integrity_blocked` toast in `ws.ts`.
3. `[x]` **Phase 4.3** — Marked Wave 4 `[x]` in `docs/VFS_ARCHITECTURE.md`, bumped all 6 manifests to `0.9.0-rc29` (`versionCode 48`), tagged `v0.9.0-rc29`.

## VFS v2 Wave 3 Complete (2 of 2)
1. `[x]` **Phase 3.1 (`86e419f`)** — Added 1024-safe Normal Drive (`ADv1|`) & Zero-Knowledge Vault (`ADV1:`, AES-256-GCM) caption codec (`caption_codec.go`, `caption_codec_test.go`), `WithUploadCaption` + clean real `.zip` filenames (`gotd_blobs.go`), and wired captions across single/ZIP/dir uploads (`upload_caption.go`).
2. `[x]` **Phase 3.2** — Added embedded `.aerodrive_manifest.json` (`zip_manifest.go`, hidden from UI in `readZipStatAndOffsets` & `routes_transfers_dir_zip.go`), append-only Normal/Vault Ops Events (`ops_events.go`, `ops_events_test.go`), non-blocking rename/move emission (`routes_nodes.go`, `server.go`, `main.go`), and updated `docs/VFS_ARCHITECTURE.md`.

## VFS v2 Wave 2 Complete (2 of 2)
1. `[x]` **Phase 2.1 (`1306c88`)** — Added pre-upload SQLite `PRAGMA quick_check` + sudden-drop guard (`integrity_gate.go`, `integrity_gate_test.go`), wired `CheckPreUploadIntegrity` & `RecordLastSyncedNodeCount` in `sync_wire.go`, and wired `AllowExplicitBulkDrop` in `reset.go` & `repo_trash.go`.
2. `[x]` **Phase 2.2** — Added modular GFS Time-Machine retention policy (`snapshot_policy.go`, `snapshot_policy_test.go`: 3 Latest + 7 Daily + 4 Weekly + Pinned/Milestone + optional Monthly/Yearly), upgraded `tg/vfs_prune.go` (skips `vault_header.json`), shared `pruneRemoteSnapshotsBestEffort` in `sync_wire.go` for Normal + Vault, updated `docs/VFS_ARCHITECTURE.md`.

## VFS v2 Wave 1 Complete (3 of 3)
1. `[x]` **Phase 1.1 (`5d808ba`)** — Added `docs/VFS_ARCHITECTURE.md` living 4-layer VFS v2 blueprint & wave tracker.
2. `[x]` **Phase 1.2 (`efce82f`)** — Added VFS v2 schema versioning (`PRAGMA user_version = 2` + `meta.min_reader_version`), `ERR_VFS_VERSION_TOO_NEW` guard, removed rigid `CHECK` locks, added `ext_json`, `node_props` (+ `props.go` helpers), Layer 4 hooks (`rev`, `updated_by_device`), and `vfs_v2_test.go`.
3. `[x]` **Phase 1.3** — Split device-local `local_state.db` (`transfer_jobs`, `sync_folders`, `pending_tg_deletes`) from cloud `normal_vfs.db` (`paths.go`, `local_db.go`, `db_wire.go`, `main.go`, `api`, `pcsync`, `local_db_test.go`).

## `v0.9.0-rc28` Complete (3 of 3)
1. `[x]` **CSS Scrollbars** — Added global `*::-webkit-scrollbar` before `.no-scrollbar` (`tokens.css`) to disable Linux WebKitGTK overlay scrollbars bleeding through modals.
2. `[x]` **Safe Fresh Reset** — Added `StreamChunkCache.ClearAll()` (`stream_cache.go`); guarded `handleCreateStorageChannel` reset strictly by `prevMissing` (`routes_storage.go`); added `clearAll()` (`useTransferStore.ts`); cleared selection/transfers/widget/thumb cache on `storage.channel_missing` (`ws.ts`) and `cache_reset` (`StorageChannelModal.tsx`).
3. `[x]` **Version Bump** — Bumped all 6 manifests to `0.9.0-rc28` (Android `versionCode 47`).

## `v0.9.0-rc27` Complete (2 of 2)
1. `[x]` **Phase 1 (`c5d4dfc`)** — Online channel-delete detection (`sync_watcher.go`), delete replaced unreferenced FUSE PDF blobs in Telegram (`write_hooks.go`, `main.go`, `fuse_write_linux.go`), live thumb refresh broadcast (`fuse_thumb_wire.go`), generalized `.pdf.*` temp name cleanup (`fuse_commit_helpers_linux.go`, `fuse_write_handle_linux.go`), extended `fuse_rename_linux_test.go`.
2. `[x]` **Phase 2 (`rc27`)** — `node.updated_at` thumb cache-bust (`FileCard.tsx`), raised modal z-index to `z-[60]` with `overscroll-contain` (`dialog.tsx`, `ResponsiveSheet.tsx`), bumped all 6 manifests to `0.9.0-rc27` (`versionCode 46`).

## `v0.9.0-rc26` Complete (2 of 2)
1. `[x]` **Phase 1 (`306963a`)** — Fixed FUSE `Rename` SQLite columns (`zip_offset`/`zip_comp_size`/`zip_comp_method`, `fuse_write_linux.go`), cleaned `.draft-*.tmp` Telegram upload names (`cleanFuseTelegramMeta`), added `fuse_rename_linux_test.go`, unified desktop downloads into `~/Downloads/AeroDrive/`.
2. `[x]` **Phase 2 (`rc26`)** — Timestamp transfer sorting (`types.ts`, `useTransferStore.ts`, `TransferDrawer.tsx`), Vault `"In Development"` modal with **Ignore** button (`VaultTopBanner.tsx`), `Downloads/AeroDrive` toast text (`ws.ts`, `downloadBatch.ts`), bumped all 6 manifests to `0.9.0-rc26` (`versionCode 45`).

## `v0.9.0-rc25` Complete (2 of 2)
1. `[x]` **Phase 1 (`1bec40e`)** — FUSE PDF `tg.WithUploadMeta` + `Rename` MIME/category/offset reset (`fuse_write_handle_linux.go`, `fuse_write_linux.go`), async `202 Accepted` desktop downloads + 2-worker individual batch jobs + `ResumeJob` on cancel (`routes_download.go`, `routes_download_batch.go`, `routes_download_batch_individual.go`).
2. `[x]` **Phase 2 (`rc25`)** — Split `downloadBatch.ts`, wired async `202` desktop downloads & completion toast (`download.ts`, `ws.ts`), dynamic `TransferDrawer` header + exact status rank keys (`TransferDrawer.tsx`), bumped all 6 manifests to `0.9.0-rc25` (`versionCode 44`).

## `v0.9.0-rc24` Complete (2 of 2)
1. `[x]` **Phase 1 (`5f88f3a`)** — FUSE PDF atomic-rename thumbnail regeneration & overwrite `updated_at` bump (`fuse_write_linux.go`, `fuse_thumb_wire.go`, `R23-02`); in-app Offline Mode off → immediate channel verification + guaranteed `storage.channel_missing` broadcast (`routes_system.go`, `net_monitor.go`, `R23-05`).
2. `[x]` **Phase 2 (`rc24`)** — Dark-mode WebKitGTK country `<select>` (`PhoneOtpForm.tsx`, `UX-PC`), active-first transfer list (`TransferDrawer.tsx`), and bumped all 6 manifests to `0.9.0-rc24` (`versionCode 43`).

## `v0.9.0-rc23` Complete (3 of 3)
1. `[x]` **Phase 1 (`5aeed58`)** — Single-instance engine PID guard (`instance_guard*.go`, `main.go`), clean pre-install `pkill` stop in Linux update command (`routes_update.go`, `routes_update_test.go`), and 3s `StartNetMonitor` interval.
2. `[x]` **Phase 2 (`5e70517`)** — Android default-browser update link (`EngineBridgePlugin.kt`, `externalLink.ts`, `UpdateAvailableModal.tsx`, `R22-00B`), instant `"Waiting for network..."` UI (`download.ts`, `TransferRow.tsx`, `ws.ts`, `R22-07`), and zero-flash PDF pinch-zoom (`usePdfPinchZoom.ts`, `R22-09`).
3. `[x]` **Phase 3 (`rc23`)** — Bumped all 6 manifests to `0.9.0-rc23` (Android `versionCode 42`), ran full Go/TS/line-cap/parity gates, pushed `main`, and tagged `v0.9.0-rc23`.

## `v0.9.0-rc22` Complete (5 of 5)
1. `[x]` **Phase 1 (`0d4578d`)** — FUSE PDF/image real thumbnail extraction & sync (`fuse_write_handle_linux.go`, `fuse_thumb_wire.go`, `main.go`, `R21-01`), `waiting_network` stream pause/retry (`routes_stream_job.go`, `routes_stream.go`, `R21-03`), and 15s live sync fallback (`sync_watcher.go`, `R21-04`).
2. `[x]` **Phase 2 (`ea898cb`)** — Deleted channel detection (`gotd_verify.go`, `gotd_verify_test.go`, `routes_storage.go`), startup & offline→online reconnect guard (`net_monitor.go`, `UX-ANDROID`), and restored `routes_update_test.go` tests.
3. `[x]` **Phase 3 (`91f2ef4`)** — Range-resumable Android MediaStore downloads (`SafDownloadHelper.kt`, `SafTransferPlugin.kt`, `R21-03`) and native `DownloadManager` APK updater (`EngineBridgePlugin.kt`, `externalLink.ts`, `UpdateAvailableModal.tsx`).
4. `[x]` **Phase 4 (`07de4e9`)** — Stacked full-width Trash grid buttons (`TrashItemCard.tsx`, `R21-06`), pan-delta + double-rAF PDF pinch-zoom (`usePdfPinchZoom.ts`, `R21-08`), and Linux PC wheel acceleration (`useLinuxWheelAccel.ts`, `VirtualFileGrid.tsx`).
5. `[x]` **Phase 5 (`rc22-p5`)** — Added `RELEASE_BEFORE_NOTES.md` & `PENDING_FEATURES.md`; bumped all 6 manifests to `0.9.0-rc22` (Android `versionCode 41`); passed full race/lint/build/line-cap/parity gates.

## `v0.9.0-rc21` Complete (5 of 5)
1. `[x]` **Phases 1–5 (`8c2a203`..`0d83f32`)** — FUSE in-place dedup/upsert & real `Statfs`, thumb hardening & Virtual ZIP thumbs, network-drop auto-pause, silent `drive.refresh`, Trash grid fix, double-buffered PDF pinch-zoom, `fish`-safe updater, `+91` picker, `versionCode 40`.

## `v0.9.0-rc20` Complete (4 of 4)
1. `[x]` **Phases 1–4 (`91cc9c3`..`e47a270`)** — `LogoutLocal()` + primary-DC session verification (`R19-08`), isolated `zip_entry` thumbs, stream `job_id` pause/cancel, FUSE atomic replace + transfer progress, native OS browser links, Trash dblclick, non-passive PDF pinch, touch-drag top-edge fix, `versionCode 39`.

## `v0.9.0-rc19` Complete (4 of 4)
1. `[x]` **Phases 1–4 (`aabda91`..`504201e`)** — Async PDF/video `thumb_size` + `drive.refresh`, drag-cancel & `thumbFailed` reset, Linux dashed drop overlay, password Caps-Lock CSS, `clearClipboard()`, Trash Grid/List view & deep breadcrumbs, Android live download progress, synchronous PDF pinch-zoom, post-v1.0 backlog (`### 4.6`), `versionCode 38`.

## `v0.9.0-rc18` Hotfix Complete
1. `[x]` **`AUTH_KEY_DUPLICATED` (406) & Honest Verify Channel** — Added `AUTH_KEY_DUPLICATED` to `IsSessionRevokedErr` (`user_client.go`) & `auth_helpers.go`; returned `exists: false, reason: "session_expired"` in `gotd_verify.go` & updated `SettingsAppearanceAndStorage.tsx` toast handling; persisted daily tray hint (`desktop/main.go`); switched `Sidebar.tsx` storage bar to 100 GB linear scale (no "100 GB"/"%" labels); added FUSE `Open`/`Read` `log.Printf` diagnostics (`fuse_file_linux.go`); bumped all 6 manifests to `0.9.0-rc18` (`versionCode 37`).

## `v0.9.0-rc17` Complete (3 of 3)
1. `[x]` **Phase 1 (`6dff73e`)** — Wails `SingleInstanceLock` + 1-time Linux `notify-send` tray hint (`N16-02`/`N16-01`); `forceLazyUnmount` stale `ENOTCONN` cleanup + remove empty `~/AeroDrive` on unmount (`N16-04`/`N16-05`); `fs.FileFsyncer`/`fs.NodeFsyncer` (`R16-01`/`R16-02`); `meta.last_push_ts` + `pruneRemotelyDeletedNodes` cutoff fix + test (`R16-05`); `ActualBytes` stat (`R16-11`); `"deduped": true` + upfront `"status": "queued"` broadcasts (`R16-06`).
2. `[x]` **Phase 2 (`0bb9159`)** — Dynamic `actual_bytes` storage bar + `0 files` space (`Sidebar.tsx`, `types.ts`, `UX-01`/`R16-11`); transparent DPR-scaled `<canvas>` drag ghost (`dragGhost.ts`, `FileCard.tsx`, `R16-08`); `thumbCacheVersion` cache-bust + moved **Clear Thumbnail Cache** into `SettingsEngineAndSecurity.tsx` (`R16-16`); cleared `.aeroconfig` passphrase across tabs (`QrConfigTransferModal.tsx`, `R16-13`); collapsible n-level Trash tree (`TrashAndRepackView.tsx`, `R16-04`); `dragend`/`blur` drop fallback (`useNativeFileDrop.ts`, `R16-06`); PDF thumb timeout `6500ms` + `ExtractPdfThumbPdftoppm` (`clientThumb.ts`, `thumbs/pdf_thumb.go`, `routes_transfers_dir_helpers.go`, `N16-06`).
3. `[x]` **Phase 3 (`rc17-p3`)** — SAF ZIP `empty_dir` multipart + `insertEmptySubfolders` (`SafFolderHelper.kt`, `routes_transfers_zip*.go`, `R16-19`); `downloadBatch(..., 'individual')` subfolder lookup + 200ms `safDownloadProgress` (`SafTransferPlugin.kt`, `download.ts`, `R16-20`); PDF pinch-midpoint scroll preservation (`PdfViewer.tsx`, `R16-22`); touch-drag `visibilitychange`/`pointercancel`/top-edge watchdog (`useTouchDrag.ts`, `R16-23`); bumped all 6 manifests to `0.9.0-rc17` (`versionCode 36`).

## `v0.9.0-rc16` Complete (5 of 5)
1. `[x]` **Phase 1 (`50c7232`)** — Linux FUSE in-place edit/save & real timestamps (`F-20`, `F-19`); hardened `pcsync/ignore.go` + silent `ErrNotExist` (`F-21`); cross-device Trash delete pruning (`P-10`); batch download pause & cancel JSON (`F-12`, `F-29`); `POST /api/v1/thumbs/clear-cache` (`P-05`), GitHub Atom fallback (`UX-04`), 60s fallback poll (`F-33`).
2. `[x]` **Phase 2 (`4d642d2`)** — Added `minimize_to_tray_on_close`, `auto_mount_on_startup`, `launch_on_system_startup` (`config.go`); `700ms` + `fusermount3 -uz` lazy unmount (`mount_linux.go`, split `fuse_root_linux.go`); concurrent `Shutdown()` (`server_shutdown.go`) + `1500ms` exit (`main.go`, `proc_unix.go`); `fyne.io/systray` tray (`desktop/tray.go`), `--minimized` + `OnBeforeClose` hide + `QuitApp`, Linux/Windows `SetAutostart`/`GetAutostart` (`desktop/autostart.go`), and Settings UI toggles (`MountStatusSection.tsx`, `SettingsDesktopAndShortcuts.tsx`).
3. `[x]` **Phase 3 (`ef22aab`)** — `POST /api/v1/transfers/inspect-local-paths` + Wails `--wails-drop-target`/`MutationObserver` + folder drop modal + preview drop guard (`F-01`, `F-15`); SVG drag ghost pill (`F-02`); `Shift+Arrow` unselect (`F-05`); cut opacity (`F-07`); modal `backdrop-blur-[3px]` (`F-09`); 150ms delayed shimmer (`F-17`); `.aeroconfig` picker fix (`F-24`); sleek `AeroToaster` (`F-25`/`F-34`); Clear Thumbnail Cache (`P-05`); Trash folder grouping (`F-22`).
4. `[x]` **Phase 4 (`4edacf7`)** — Cleared terminal `failed` jobs in `clearCompleted` (`useTransferStore.ts`), added `dismissed` + `isFullHeight` guard (`TransferDrawer.tsx`, `F-12`); fixed `ImageLightbox.tsx` cached-load race (`F-14`); added `extractPdfThumbWebP` (`clientThumb.ts`, `uploadRunner.ts`) and PDF thumb display (`FileCard.tsx`, `F-15`).
5. `[x]` **Phase 5 (`rc16-p5`)** — Android SAF empty subfolders + live 200ms `safUploadProgress` (`SafFolderHelper.kt`, `SafTransferPlugin.kt`, `download.ts`, `F-27`/`F-28`); `readTimeout = 0` + aggregate `MobileTransferBanner` (`F-29`/`F-33`); `PdfViewer` free 2D panning (`F-32`); dynamic touch-drag auto-scroll + hide `SelectionActionBar` (`useTouchDrag.ts`, `F-30`); bumped all 6 manifests to `0.9.0-rc16` (`versionCode 35`).

## `v0.9.0-rc15` Complete (5 of 5)
1. `[x]` **Phase 1 (`2668087`)** — Linux FUSE `Uid`/`Gid` + `Statfs` + `Setattr`/`truncateTo` (`S6-06`), PC Auto-Sync debounced delete→Trash (`S6-02`), pause progress preservation & cancelled guard (`S5-05`/`S5-06`), ZIP pause/resume + in-flight upload guard (`S2-09`), batch ZIP mid-cancel cleanup & GC (`S8-05` backend).
2. `[x]` **Phase 2 (`d6872c1`)** — `local_cache_cap_mb` (`16..512`, default `64`) + custom `#RRGGBB` `accent_color` (`S8-12`, `N-01`), hash-matched Normal-only thumb disk LRU cache (`cache_disk_lru.go`), auto RAM purger + `POST /api/v1/system/purge-ram` (`ram_purger.go`, `S2-04`/`UX-05`), 30s sync-pull throttle + `useAuthedMediaUrl` cap `120` (`S8-12`), `.aeroconfig` export path & restore confirmation (`S9-03`).
3. `[x]` **Phase 3 (`95730cb`)** — Marquee portal + `.aero-view-enter` fix + `consumeJustDragged()` (`S3-03`), 2-line list row wrap (`S3-04`), Move modal overflow + `useDriveKeyboardNav` (`S3-07`), live-store `pasteClipboardNodes` (`S3-09`), `zip_folder` color/drop + compact `#RRGGBB` `FolderColorPicker` (`S3-08`/`S7-05`/`N-04`), modal backdrop (`S1-07`), window-level `useNativeFileDrop` overlay (`S2-08`).
4. `[x]` **Phase 4 (`38626c8`)** — Disabled inline audio preview + Download/VLC card (`S2-02`), normal-flow PDF header (`S4-07`/`S4-08`), lightbox zoom event stoppers + functional `zoomIn`/`zoomOut` (`S4-04`), PDF 2-finger pinch-to-zoom (`S8-07`), async `HoldToConfirmButton` `"Deleting..."` lock (`S7-02`), global toast dedupe + hard failsafe timer + tap-to-dismiss (`UX-05`), custom `#RRGGBB` accent picker + Local Cache Cap slider (`N-01`/`S8-12`), modern PC `Sidebar` (`UX-05`).
5. `[x]` **Phase 5 (`rc15-p5`)** — Android SAF folder picker/tree upload (`SafFolderHelper.kt`, `N-05`), native `cancelDownload` + pending `MediaStore` cleanup (`S8-05`), portaled `TouchDragGhost` + rAF edge auto-scroll (`S8-06`), hide `<MobileUploadFab />` during multi-select (`N-06`), all 6 manifests bumped to `0.9.0-rc15` (`versionCode 34`), pushed to `origin main`.

## Prior Releases
- **`v0.9.0-rc14`:** `[x]` Phases 1–9 complete (`3212c72`..`209a2a1`) + CI/audit hotfixes.
- **`v0.9.0-rc13`:** `[x]` Tagged & pushed at `2b0bae1` (Android `versionCode 32`).

## Next Step
- Continue with `v0.9.0-rc36` **Phase 2** (auto-merge multi-part reader `engine/multipart_reader.go` + download/stream/batch wiring).
