# STATE.md — AeroDrive Roadmap & Active Tasks (Max 40 Lines)

**Current Phase:** `v0.9.0-rc14` — Phase 6 of 9 Complete (Local Commit)
**Active Branch:** `main` (base `v0.9.0-rc13` / `2b0bae1`, target `v0.9.0-rc14` `versionCode 33`; push only in Phase 9)

## Phase Roadmap
- **Phase 1–7 (`v0.9.0-rc13`):** `[x]` Tagged & pushed at `2b0bae1` (Dual VFS, MTProto, RAM ring, Vault, Thumbs, Sync, PC Sync, FUSE, Android, CI/CD).

## `v0.9.0-rc14` Progress (6 of 9 Done — Local Only)
1. `[x]` **Phase 1 (`3212c72`) — Backend Re-Pack, Empty Folders, Archive Filter & Folder Dedup.**
2. `[x]` **Phase 2 (`efd54cb`) — Dedup Thumbs, RAM Spike GC, Stream 502 Retry & Batch ZIP Progress.**
3. `[x]` **Phase 3 (`966e7ac`) — Mid-Stream Pause/Resume, True Offline Detection & `.aeroconfig` Sync.**
4. `[x]` **Phase 4 (`550fad6`) — Writable Linux FUSE Mount & Wails Native Drag-Drop Guard.**
5. `[x]` **Phase 5 (`2e60223`) — Linux Backdrop CSS Fix, Non-Cropped Thumbnails & Lightbox RAM Purge.**
6. `[x]` **Phase 6 — Desktop Selection, Marquee, Copy/Cut/Paste, Smart Rename, Color Picker & Move Modal:**
   - Floating bottom-center `SelectionActionBar`, container-width folder grid columns (`VirtualFileGrid`).
   - Scoped additive `useMarqueeSelect` (2px edge hit, `userSelect: 'none'`).
   - Wired `Ctrl+C` / `Ctrl+X` / `Ctrl+V` (`useDesktopShortcuts` + `VirtualFileGrid`).
   - Smart `RenameModal` (stem auto-select + extension-change warning), custom `FolderColorPicker` (`NewFolderModal`, `FileActionMenu`).
   - `MoveFolderModal` keyboard nav (`ArrowUp`/`ArrowDown`/`Enter`/`Backspace`) + root icon breadcrumbs; `activeDraggedIds` self-drop guard + compact drag ghost (`FileCard`, `FileCardListRow`).
7. `[ ]` **Phase 7–9:** Pending user prompt (`Continue Phase 7`).

## Recent Milestones
- `[x] v0.9.0-rc14 (phase 6)` — Local commit only (no push until Phase 9).
- `[x] v0.9.0-rc14 (phase 5)` — Local commit `2e60223`.
- `[x] v0.9.0-rc14 (phase 4)` — Local commit `550fad6`.
- `[x] v0.9.0-rc14 (phase 3)` — Local commit `966e7ac`.
- `[x] v0.9.0-rc14 (phase 2)` — Local commit `efd54cb`.
- `[x] v0.9.0-rc14 (phase 1)` — Local commit `3212c72`.
