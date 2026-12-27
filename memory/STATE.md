# STATE.md — AeroDrive Roadmap & Active Tasks (Max 40 Lines)

**Current Phase:** `v0.9.0-rc15` — Phase 1 of 5 Complete (Local Commit Only; No Push Until Phase 5)
**Active Branch:** `main` (`0.9.0-rc14`, Android `versionCode 33` — bump to `0.9.0-rc15` / `34` in Phase 5)

## `v0.9.0-rc15` Roadmap
1. `[x]` **Phase 1 (`rc15-p1`)** — Linux FUSE `Uid`/`Gid` + `Statfs` + `Setattr`/`truncateTo` (`S6-06`), PC Auto-Sync debounced delete→Trash (`S6-02`), pause progress preservation & cancelled guard (`S5-05`/`S5-06`), ZIP pause/resume + in-flight upload guard (`S2-09`), batch ZIP mid-cancel cleanup & GC (`S8-05` backend).
2. `[ ]` **Phase 2** — Pending handoff spec.
3. `[ ]` **Phase 3** — Pending handoff spec.
4. `[ ]` **Phase 4** — Pending handoff spec.
5. `[ ]` **Phase 5** — Version bump to `0.9.0-rc15` (`versionCode 34`), final verification, push.

## Prior Releases
- **`v0.9.0-rc14`:** `[x]` Phases 1–9 complete (`3212c72`..`209a2a1`) + CI/audit hotfixes (`RC14-AUDIT-HOTFIX`, `RC14-CI-RELEASE-FIX`).
- **`v0.9.0-rc13`:** `[x]` Tagged & pushed at `2b0bae1` (Android `versionCode 32`).

## Next Step
- Proceed to `v0.9.0-rc15` **Phase 2** (do not push until Phase 5 completes).
