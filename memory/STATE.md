# STATE.md — AeroDrive Roadmap & Active Tasks (Max 40 Lines)

**Current Phase:** `v0.9.0-rc14` — Phase 3 of 9 Complete (Local Commit)
**Active Branch:** `main` (base `v0.9.0-rc13` / `2b0bae1`, target `v0.9.0-rc14` `versionCode 33`; push only in Phase 9)

## Phase Roadmap
- **Phase 1–7 (`v0.9.0-rc13`):** `[x]` Tagged & pushed at `2b0bae1` (Dual VFS, MTProto, RAM ring, Vault, Thumbs, Sync, PC Sync, FUSE, Android, CI/CD).

## `v0.9.0-rc14` Progress (3 of 9 Done — Local Only)
1. `[x]` **Phase 1 (`3212c72`) — Backend Re-Pack, Empty Folders, Archive Filter & Folder Dedup:** `RepackVolume` FK cleanup, `RepackFolderTree` (mixed/empty), empty nested subfolders in ZIP & PC Auto-Sync, `zip_folder` → `other` + `Others` filter, folder `deduped` & `transfer.dir_summary` fix.
2. `[x]` **Phase 2 (`efd54cb`) — Dedup Thumbs, RAM Spike GC, Stream 502 Retry & Batch ZIP Progress:** Dedup `thumb_blob_id`+cache copy, sibling thumb lookup, `BiLinear.Scale` + debounced `FreeOSMemory`, 250ms stream retry + `8 MB` range + 2-block prefetch, live batch ZIP `transfer.progress`.
3. `[x]` **Phase 3 — Mid-Stream Pause/Resume, True Offline Detection & `.aeroconfig` Sync:**
   - Added `transferPauseGate` + `/pause`, `/resume`, `/pause-all`, `/resume-all` wired into `countingReader` & `TransferDrawer.tsx`.
   - Tightened `net_monitor.go` to `8s` interval / `2s` TCP dial, immediate `network.status` on WS connect (`ws_hub.go`), and `POST /api/v1/system/net-check` probe from `ws.ts` `handleBrowserOnline`.
   - Expanded `.aeroconfig` export/import (`routes_config_transfer.go`) to persist all existing `AppConfig` fields & hydrate stores immediately in `QrConfigTransferModal.tsx`.
4. `[ ]` **Phase 4–9:** Pending user prompt (`Continue Phase 4`).

## Recent Milestones
- `[x] v0.9.0-rc14 (phase 3)` — Local commit only (no push until Phase 9).
- `[x] v0.9.0-rc14 (phase 2)` — Local commit `efd54cb`.
- `[x] v0.9.0-rc14 (phase 1)` — Local commit `3212c72`.
