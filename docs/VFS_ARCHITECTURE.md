# AeroDrive — VFS v2 & Core Engine Architecture

## Current Verified Baseline
- **Release:** `v0.9.0-rc42` (Android `versionCode 61`) — full 13-phase v0.9.0-rc42 hardening across Vault security, VFS sync, transfers, media streaming, thumbnails, bot pool, PC Sync, FUSE, desktop tray, Android SAF/IME/biometrics, mobile 360px/touch UX, desktop keyboard UX, a11y/contrast/motion, and CI/supply-chain gates.

## Golden Pre-VFS Snap-Back Baseline
- **Commit:** `6ce0a44` (`v0.9.0-rc28`, Android `versionCode 47`) — 0 open bugs verified across PC & Android.

## 4-Layer Architecture Overview

### Layer 1 — Unbreakable VFS v2 Schema + Cloud/Local 2-DB Split (Wave 1)
- **Cloud DB (`normal_vfs.db` / encrypted `vault_vfs.vdb`)**: Pure portable Drive index (`meta`, `blobs`, `nodes`, `node_props`, `sync_deltas`). Zero machine-local paths or transient device queues.
- **Local DB (`local_state.db`)**: Device-only transient state (`transfer_jobs`, `sync_folders`, `pending_tg_deletes`). Never uploaded to Telegram.
- **Forward-Compat Guard**: `PRAGMA user_version` + `meta.min_reader_version`. Older apps encountering a newer VFS return `ERR_VFS_VERSION_TOO_NEW` instead of corrupting data.
- **Zero-Migration Extensibility**: No brittle SQLite `CHECK(...)` locks on `nodes`/`blobs`; `nodes.ext_json` for single-value metadata; `node_props(node_id, namespace, key, value_json)` for multi-value features (Tags, Albums, File Versions, Public Links, Comments).
- **Files**: `backend/internal/vfs/schema.go`, `migrations.go`, `props.go`, `local_db.go`, `normal_db.go`, `vault_db.go`.

### Layer 2 — Tiered Immutable Snapshot Vault + Integrity Gate (Wave 2)
- **Pre-Upload Integrity Gate**: `PRAGMA quick_check` + >50% unexpected node-drop guard before uploading VFS to `#Normal-VFS-Backups` or `#Vault-VFS-Backups`.
- **GFS Time-Machine Retention**: 3 Latest + 7 Daily (`KeepDaily: 7`) + 4 Weekly (`KeepWeekly: 4`) + 5 Manual (`KeepManual: 5`) + Pinned Pre-Migration Milestones (`KeepMonthly: 0`).
- **How to Extend**: Add new retention tiers (e.g., Monthly, Yearly, User-Pinned) inside `snapshot_policy.go` without touching other layers.

### Layer 3 — Self-Describing Telegram Layer + Zero-VFS Rebuild (Wave 3 & Wave 4)
- **Normal Drive**: Clean real filenames + 1024-safe captions (1 readable line + compact `ADv1` metadata keyed by Parent Folder ID).
- **Encrypted Vault (Zero-Knowledge)**: Zero plaintext in captions — metadata encrypted with Vault master key (`ADV1:<ciphertext>`).
- **ZIP Bundles**: Embedded `.aerodrive_manifest.json`; individual files uploaded inside a `zip_folder` carry that folder's `pid`; bulk folder renames post 1 tiny append-only Ops Event in `#Normal-VFS-Backups` or `#Vault-VFS-Backups` (thumbnails live in `#Thumbnails` and `#Vault-Thumbnails`).
- **Disaster Rebuild**: Reconstruct full Normal Drive or unlocked Vault tree directly from Telegram.

### Layer 4 — Multi-Device Live Merge (Hooks in Wave 1, Full Activation in `v1.1+`)
- **Reserved Now**: `nodes.rev` and `nodes.updated_by_device` + `sync_deltas` table ready for conflict-free delta sync in `v1.1+`.

## Wave & Phase Commit Tracker
- [x] **Baseline**: `6ce0a44` (`v0.9.0-rc28`)
- [x] **Wave 1**: Phase 1.1 (`docs/VFS_ARCHITECTURE.md`) | Phase 1.2 (Schema v2 + Guard + Extensibility) | Phase 1.3 (Cloud/Local 2-DB Split)
- [x] **Wave 2**: Phase 2.1 (Integrity Gate) | Phase 2.2 (GFS Time-Machine Snapshots)
- [x] **Wave 3**: Phase 3.1 (Normal + Vault Caption Codec) | Phase 3.2 (ZIP Manifest + Bulk Rename Ops Event)
- [x] **Wave 4**: Phase 4.1 (Zero-VFS Rebuild Engine) | Phase 4.2 (Settings Rebuild UI + Version Lock Banner) | Phase 4.3 (E2E Tests + RC Bump)
