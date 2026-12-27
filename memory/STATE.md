# STATE.md — AeroDrive Roadmap & Active Tasks (Max 40 Lines)

**Current Phase:** `v0.9.0-rc14` — All 9 Phases Complete (Pushed to `main`; Tag Pending User Approval)
**Active Branch:** `main` (`0.9.0-rc14`, Android `versionCode 33`)

## Phase Roadmap
- **Prior Releases (`v0.9.0-rc13`):** `[x]` Tagged & pushed at `2b0bae1` (Android `versionCode 32`).

## `v0.9.0-rc14` Complete (9 of 9)
1. `[x]` **Phase 1 (`3212c72`)** — Re-Pack FK & mixed/empty folders, empty nested subfolders + PC Auto-Sync, `zip_folder` → `other` + `Others` filter, folder `deduped` summary fix.
2. `[x]` **Phase 2 (`efd54cb`)** — Dedup thumb reuse, `BiLinear` + debounced `FreeOSMemory`, stream 502 retry + `8 MB`/2-block prefetch, live batch ZIP progress.
3. `[x]` **Phase 3 (`966e7ac`)** — Real mid-stream pause/resume, 8s/2s true offline detection + `net-check`, full `.aeroconfig` settings export/import.
4. `[x]` **Phase 4 (`550fad6`)** — Wails `DragAndDrop` + `upload-local-paths` + HTML hijack guard, writable Linux Pure-Go FUSE mount.
5. `[x]` **Phase 5 (`2e60223`)** — Linux `backdrop-blur` white-bg fix, `object-contain` thumbs, Lightbox ephemeral blob RAM purge.
6. `[x]` **Phase 6 (`574d957`)** — Floating selection bar, responsive folder grid, marquee fix, `Ctrl+C/X/V`, smart rename, `FolderColorPicker`, Move keys & self-drop guard.
7. `[x]` **Phase 7 (`afbd30b`)** — Native Android IME inset (`--aero-kb-inset`), touch-drag dim/ghost, PDF swipe fix, clean consumer video player.
8. `[x]` **Phase 8 (`209a2a1`)** — 6 cross-platform accent palettes, collapsible right Transfers panel, responsive Settings & customizable shortcuts.
9. `[x]` **Phase 9 (Release Bump)** — All 6 manifests bumped to `0.9.0-rc14` (`versionCode 33`), full gates green, pushed to `origin main` (no tag yet).

## Next Step
- User confirms pushing tag `v0.9.0-rc14` to trigger GitHub Actions release builds.
