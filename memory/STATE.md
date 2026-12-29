# STATE.md — AeroDrive Roadmap & Active Tasks (Max 40 Lines)

**Current Phase:** `v0.9.0-rc16` — All 5 Phases Complete (Pushed to `origin main`; Tag Pending)
**Active Branch:** `main` (`0.9.0-rc16`, Android `versionCode 35`)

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
- Monitor GitHub Actions CI (`ci.yml`) and push tag `v0.9.0-rc16` when ready to cut release builds.
