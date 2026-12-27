# STATE.md — AeroDrive Roadmap & Active Tasks (Max 40 Lines)

**Current Phase:** `v0.9.0-rc14` — Phase 2 of 9 Complete (Local Commit)
**Active Branch:** `main` (base `v0.9.0-rc13` / `2b0bae1`, target `v0.9.0-rc14` `versionCode 33`; push only in Phase 9)

## Phase Roadmap
- **Phase 1–7 (`v0.9.0-rc13`):** `[x]` Tagged & pushed at `2b0bae1` (Dual VFS, MTProto, RAM ring, Vault, Thumbs, Sync, PC Sync, FUSE, Android, CI/CD).

## `v0.9.0-rc14` Progress (2 of 9 Done — Local Only)
1. `[x]` **Phase 1 (`3212c72`) — Backend Re-Pack, Empty Folders, Archive Filter & Folder Dedup:** `RepackVolume` FK cleanup, `RepackFolderTree` (mixed/empty), empty nested subfolders in ZIP & PC Auto-Sync, `zip_folder` → `other` + `Others` filter, folder `deduped` & `transfer.dir_summary` fix.
2. `[x]` **Phase 2 — Dedup Thumbs, RAM Spike GC, Stream 502 Retry & Batch ZIP Progress:**
   - Copied `thumb_blob_id`/offset/size + `thumbCache` on dedup hits (`dedup.go`, `routes_transfers_dedup.go`, `routes_transfers_dir.go`, `routes_transfers_dir_helpers.go`), sibling thumb lookup in `routes_thumbs.go`, `drive.refresh` on dedup hit.
   - Added 15 MB image / 100 MB video thumb guards in folder uploads (`routes_transfers_dir_helpers.go`).
   - Switched `encoder.go` to `draw.BiLinear.Scale` + `nil`ed `raw`/`src` + debounced `runtime.GC()` / `debug.FreeOSMemory()` (`routes_thumbs.go` / `routes_thumbs_helpers.go`).
   - Added 250ms stream 502 auto-retry, `8 MB` open range, and 2-block ahead prefetch (`routes_stream.go`).
   - Added `job_id` query param (`download.ts`) + live throttled 250ms `transfer.progress` in `routes_download_batch_stream.go`.
3. `[ ]` **Phase 3–9:** Pending user prompt (`Continue Phase 3`).

## Recent Milestones
- `[x] v0.9.0-rc14 (phase 2)` — Local commit only (no push until Phase 9).
- `[x] v0.9.0-rc14 (phase 1)` — Local commit `3212c72`.
- `[x] v0.9.0-rc13` — Tagged & pushed on `origin` (`2b0bae1`, Android `versionCode 32`).
