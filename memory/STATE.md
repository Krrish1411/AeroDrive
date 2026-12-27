# STATE.md — AeroDrive Roadmap & Active Tasks (Max 40 Lines)

**Current Phase:** `v0.9.0-rc14` — Phase 8 of 9 Complete (Local Commit)
**Active Branch:** `main` (base `v0.9.0-rc13` / `2b0bae1`, target `v0.9.0-rc14` `versionCode 33`; push only in Phase 9)

## Phase Roadmap
- **Phase 1–7 (`v0.9.0-rc13`):** `[x]` Tagged & pushed at `2b0bae1` (Dual VFS, MTProto, RAM ring, Vault, Thumbs, Sync, PC Sync, FUSE, Android, CI/CD).

## `v0.9.0-rc14` Progress (8 of 9 Done — Local Only)
1. `[x]` **Phase 1 (`3212c72`) — Backend Re-Pack, Empty Folders, Archive Filter & Folder Dedup.**
2. `[x]` **Phase 2 (`efd54cb`) — Dedup Thumbs, RAM Spike GC, Stream 502 Retry & Batch ZIP Progress.**
3. `[x]` **Phase 3 (`966e7ac`) — Mid-Stream Pause/Resume, True Offline Detection & `.aeroconfig` Sync.**
4. `[x]` **Phase 4 (`550fad6`) — Writable Linux FUSE Mount & Wails Native Drag-Drop Guard.**
5. `[x]` **Phase 5 (`2e60223`) — Linux Backdrop CSS Fix, Non-Cropped Thumbnails & Lightbox RAM Purge.**
6. `[x]` **Phase 6 (`574d957`) — Desktop Selection, Marquee, Copy/Cut/Paste, Smart Rename, Color Picker & Move Modal.**
7. `[x]` **Phase 7 (`afbd30b`) — Android IME Inset, Touch-Drag Ghost, Lightbox PDF Swipe & Video Player Redesign.**
8. `[x]` **Phase 8 — Accent Colors, Right Transfers Sidebar & Settings/Shortcuts Overhaul:**
   - Added `accent_color` (6 palettes across Dark/Light/High-Contrast) & `custom_shortcuts` (`config.go`, `config_test.go`, `routes_config_transfer.go`, `types.ts`, `accentPalettes.ts`, `useUiStore.ts`, `App.tsx`).
   - Made PC Transfers a collapsible right-side sidebar (`Sidebar.tsx`, `TransferDrawer.tsx`), removed duplicate channel link from Sidebar.
   - Widened `SettingsView` (`max-w-5xl`, mobile `grid-cols-2` tabs), visual Theme cards + Accent swatches (`SettingsAppearanceAndStorage`), customizable shortcuts with Reset Defaults (`SettingsDesktopAndShortcuts`, `useDesktopShortcuts`).
9. `[ ]` **Phase 9:** Final version bump (`0.9.0-rc14` / `versionCode 33`), full verification, push & release (`Continue Phase 9`).

## Recent Milestones
- `[x] v0.9.0-rc14 (phase 8)` — Local commit only (no push until Phase 9).
- `[x] v0.9.0-rc14 (phase 7)` — Local commit `afbd30b`.
- `[x] v0.9.0-rc14 (phase 6)` — Local commit `574d957`.
