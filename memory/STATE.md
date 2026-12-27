# STATE.md — AeroDrive Roadmap & Active Tasks (Max 40 Lines)

**Current Phase:** `v0.9.0-rc14` — Phase 1 of 9 Complete (Local Commit)
**Active Branch:** `main` (base `v0.9.0-rc13` / `2b0bae1`, target `v0.9.0-rc14` `versionCode 33`; push only in Phase 9)

## Phase Roadmap
- **Phase 1–7 (`v0.9.0-rc13`):** `[x]` Tagged & pushed at `2b0bae1` (Dual VFS, MTProto, RAM ring, Vault, Thumbs, Sync, PC Sync, FUSE, Android, CI/CD).

## `v0.9.0-rc14` Progress (1 of 9 Done — Local Only)
1. `[x]` **Phase 1 — Backend Re-Pack, Empty Folders, Archive Filter & Folder Dedup:**
   - Fixed `RepackVolume` FK cleanup (`zip_folder` + trashed `zip_entry` purge + remaining-refs guard).
   - Added `engine.RepackFolderTree` (`repack_folder.go` + `repack_folder_helpers.go`) for mixed loose+zip & empty-folder downgrade + unit tests.
   - Preserved empty nested subfolders in ZIP upload (`routes_transfers_dir.go`, `routes_transfers_dir_zip.go`, `routes_transfers_zip_helpers.go`) & PC Auto-Sync (`onDirReady` in `watcher.go`, `pcsync_wire.go`, `main.go`).
   - Moved `zip_folder` category from `'archive'` to `'other'` (idempotent DB fixup in `normal_db.go`), excluded folders from category filter (`repo_nodes.go`), added `Others` filter in `Sidebar.tsx` & `CategoryFilterDropdown.tsx`.
   - Fixed folder upload `deduped` WS event & `transfer.dir_summary` field names (`uploaded_count`/`deduped_count`/`failed_count`) in `routes_transfers_dir.go` & `ws.ts`.
2. `[ ]` **Phase 2–9:** Pending user prompt (`Continue Phase 2`).

## Recent Milestones
- `[x] v0.9.0-rc14 (phase 1)` — Local commit only (no push until Phase 9).
- `[x] v0.9.0-rc13` — Tagged & pushed on `origin` (`2b0bae1`, Android `versionCode 32`).
- `[x] v0.9.0-rc12` — Tagged on `main` (`442815e`).
