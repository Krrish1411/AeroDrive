# STATE.md — AeroDrive Roadmap & Active Tasks (Max 40 Lines)

**Current Phase:** `v0.9.0-rc14` — Phase 4 of 9 Complete (Local Commit)
**Active Branch:** `main` (base `v0.9.0-rc13` / `2b0bae1`, target `v0.9.0-rc14` `versionCode 33`; push only in Phase 9)

## Phase Roadmap
- **Phase 1–7 (`v0.9.0-rc13`):** `[x]` Tagged & pushed at `2b0bae1` (Dual VFS, MTProto, RAM ring, Vault, Thumbs, Sync, PC Sync, FUSE, Android, CI/CD).

## `v0.9.0-rc14` Progress (4 of 9 Done — Local Only)
1. `[x]` **Phase 1 (`3212c72`) — Backend Re-Pack, Empty Folders, Archive Filter & Folder Dedup.**
2. `[x]` **Phase 2 (`efd54cb`) — Dedup Thumbs, RAM Spike GC, Stream 502 Retry & Batch ZIP Progress.**
3. `[x]` **Phase 3 (`966e7ac`) — Mid-Stream Pause/Resume, True Offline Detection & `.aeroconfig` Sync.**
4. `[x]` **Phase 4 — Writable Linux FUSE Mount & Wails Native Drag-Drop Guard:**
   - Enabled Wails `DragAndDrop` + `OnFileDrop` (`desktop/main.go`), added `POST /api/v1/transfers/upload-local-paths` (`routes_transfers_paths.go`, `server.go`).
   - Added global `window` `dragover`/`drop` `preventDefault` guard, root-level drop overlay, and Wails native drop listener (`useNativeFileDrop.ts`, `App.tsx`).
   - Added `WriteHooks` (`write_hooks.go`, stubs on Windows/Android) + writable Linux FUSE `Mkdir`/`Create`/`Unlink`/`Rmdir`/`Rename` (`fuse_write_linux.go`) & `Write`/`Flush`/`Release` (`fuse_write_handle_linux.go`) wired in `main.go`.
5. `[ ]` **Phase 5–9:** Pending user prompt (`Continue Phase 5`).

## Recent Milestones
- `[x] v0.9.0-rc14 (phase 4)` — Local commit only (no push until Phase 9).
- `[x] v0.9.0-rc14 (phase 3)` — Local commit `966e7ac`.
- `[x] v0.9.0-rc14 (phase 2)` — Local commit `efd54cb`.
- `[x] v0.9.0-rc14 (phase 1)` — Local commit `3212c72`.
