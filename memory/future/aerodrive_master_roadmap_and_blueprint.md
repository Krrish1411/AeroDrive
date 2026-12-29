# AeroDrive — Master Post-Core Roadmap & Architecture Blueprint (`v1.0` to `v1.4`)

> **Status**: Active Planning Blueprint (Created while `v0.9.0-rc13` Core Drive QA is underway)
> **Rule #1**: Lock `v1.0.0 Core` (Normal Drive) first via `rc13` QA. Do not start `v1.1` code until Normal Drive is 100% stable.
> **Rule #2**: Complete `v1.1` (Bulletproof VFS Safety Net) **before** migrating years of personal Google Photos / Drive data.

---

## Release Sequencing Overview

| Milestone | Theme | Goal | Prerequisite |
| :--- | :--- | :--- | :--- |
| **`v1.0.0`** | **Core Normal Drive Lock** | Rock-solid daily-driver PC + Android Drive (zero known core bugs) | `rc13` Master QA Pass |
| **`v1.1.0`** | **Bulletproof VFS & Safety Net** | Zero data-loss guarantee even if SQLite corrupts or Telegram updates | `v1.0.0` Locked |
| **`v1.2.0`** | **Personal Cloud & Photos** | Google Photos-style Android auto-backup, EXIF Timeline, Forum Topics | `v1.1.0` Live |
| **`v1.3.0`** | **`AeroMigrate` Utility** | Standalone Go tool to import Google Takeout (Photos + Drive) cleanly | `v1.2.0` Live |
| **`v1.4.0`** | **Vault Beta & Power Polish** | Encrypted Vault, FTS5 Instant Search, Offline Pin, PC Sync v2, Analyzer | `v1.3.0` Live |

---

## Milestone 1: `v1.1.0` — Bulletproof VFS & Disaster Recovery Safety Net

**Why First?** If you migrate 2+ years of photos and documents, a single SQLite corruption or VFS schema bug must NEVER cost you your folder organization.

### 1.1 Self-Describing Telegram Captions (Zero-SQLite Fallback)
- Every uploaded file, multipart head, and ZIP bundle stores a compact, versioned JSON metadata header in its Telegram message caption (`v`, `path`, `name`, `blake3`, `mime`, `exif_ts`, `bundle_id`, `size`).
- **Rebuild Index from Telegram**: One-click recovery tool in Settings that scans the storage channel history and reconstructs the entire virtual folder tree from captions if the local DB is ever wiped or corrupted.

### 1.2 7-Day Rolling VFS Snapshots (Time Machine)
- Instead of only overwriting one latest VFS snapshot in Telegram, retain the **last 7 daily / milestone compressed VFS snapshots** (append-only, auto-pruned beyond 7).
- **1-Click Rollback**: Settings -> *VFS Time Machine* lets you restore yesterday's (or any of the last 7) clean folder tree in seconds if a bug or accidental bulk edit happens.

### 1.3 Local Metadata Auto-Backup & Pre-Flight Guard
- Automatic daily local backup of the SQLite metadata index only (`~2–5 MB`, zero media bytes) on PC and Android (`rolling 7-day retention`).
- Automatic pre-migration backup + `PRAGMA integrity_check` + SHA-256 verification before any app upgrade modifies SQLite schema.

---

## Milestone 2: `v1.2.0` — Personal Cloud, Photos Engine & Telegram Organization

**Why Second?** Turns AeroDrive from "a Telegram drive" into a lightweight personal Google One replacement without bloating the storage layer.

### 2.1 Single Storage Pool + Optional Telegram Forum Topics
- **Never split into multiple separate channels** (avoids multi-channel ID syncing, duplicate bot pool setup, and slow cross-channel moves).
- **Default Mode (Single Channel + Virtual Spaces)**: One storage channel; AeroDrive presents clean virtual views (`Drive`, `Photos`, `Device Backups`) over the same unified pool.
- **Optional Power Mode (Telegram Forum Supergroup Topics)**: Allow connecting a Forum-enabled Supergroup so Telegram itself neatly separates uploads into topics:
  - `#Drive` — manual files & folders
  - `#Photos` — camera & gallery auto-backups
  - `#Phone-Backup` — WhatsApp, screenshots, device docs
  - `#PC-Sync` — desktop synced folders
  - `#VFS-Snapshots` — rolling metadata snapshots

### 2.2 Android Native Auto-Backup (`WorkManager` Kotlin Plugin)
- Built as a lightweight native Android `WorkManager` + `ContentObserver` Capacitor plugin (never WebView JS timers, which Android kills).
- **Battery & Data Rules (User-Configurable)**: Run only on **Wi-Fi + Charging** (or battery `> 30%`), paused on metered/roaming networks.
- **Folder Picker**: Select individual Android folders (`DCIM/Camera`, `Pictures/Screenshots`, `WhatsApp Images`, `Documents`, etc.).
- **Zero-Duplicate Upload**: Pre-compute BLAKE3 hash locally; skip anything already present in VFS.
- **EXIF Date Auto-Tree**: Photos automatically file into `/Photos/YYYY/MM/` using EXIF `DateTimeOriginal` (falling back to file modified time only if EXIF is missing).

### 2.3 Dedicated "Photos" Timeline Tab
- Virtual query view over `/Photos/**` (zero duplicate storage) with a fast Month/Year scroll scrubber, grid grouping by date, and album tags — Google Photos feel inside AeroDrive.

### 2.4 "Free Up Space" (Verified Local Cleanup)
- Scans selected local phone folders, cross-checks every file's BLAKE3 hash against confirmed Telegram VFS records, and offers a safe 1-tap cleanup of **only 100% verified backed-up files** to reclaim phone storage.

---

## Milestone 3: `v1.3.0` — `AeroMigrate` (Standalone Google Takeout Importer)

**Why Separate?** Keeps the main PC/Android AeroDrive app lean and fast while giving you a heavy-duty one-time migration engine.

### 3.1 Architecture (Lightweight Pure-Go CLI / Desktop Tool)
- **Why Google Takeout instead of Google Photos/Drive APIs?** Avoids Google OAuth verification walls, daily quota caps, and Google's 2025+ Photos Library read-scope restrictions. 100% free and fast.
- **Streaming `.zip` Processing**: Reads multi-GB Google Takeout `.zip` archives directly without requiring 2x free disk space to unzip first (crucial for 8 GB RAM / tight SSD laptops).
- **JSON Sidecar Repair**: Automatically parses Google Takeout's `.json` sidecar files to restore real capture timestamps, GPS, descriptions, and album memberships directly into AeroDrive VFS metadata.
- **Smart Mapping**:
  - Google Photos -> `/Photos/YYYY/MM/` + virtual Album tags
  - Google Drive -> `/Drive/<original folder tree>`
- **Resumable Checkpoint Ledger**: Saves a local SQLite progress checkpoint so if Wi-Fi drops at 40 GB out of 100 GB, restarting resumes from the exact next file with zero duplicates.

---

## Milestone 4: `v1.4.0` — Encrypted Vault Beta & Power Polish

**Why Last?** Once Normal Drive, Disaster Recovery, Photos, and Migration are rock-solid, layer on high-value power features without risking core stability.

### 4.1 Encrypted Vault (Beta -> Stable)
- Dedicated QA cycle for Vault unlock, password change, zero-knowledge client-side encryption, encrypted thumbnails, and isolated cache wipe on lock.

### 4.2 SQLite FTS5 Instant Search
- Full-text virtual index over filenames, extensions, folder paths, and EXIF dates.
- Supports power filters (`ext:pdf`, `year:2025`, `>10mb`, `in:Photos`) with sub-10ms results across 50,000+ files and minimal RAM footprint.

### 4.3 Offline Pin ("Keep Offline")
- Pin specific critical files or folders (study notes, IDs, tickets, active docs) to a dedicated local offline store so full files open cleanly with zero internet (upgrading current metadata-only offline mode).

### 4.4 PC Auto-Sync v2 (`.aeroignore` + Conflict Safety)
- Support `.aeroignore` patterns (`node_modules/`, `.git/`, `*.tmp`, `*.part`) so junk never uploads.
- Conflict-safe naming (`filename (PC conflict YYYY-MM-DD).ext`) instead of silent overwrites.

### 4.5 Storage Analyzer & Duplicate Cleaner
- Single lightweight dashboard showing:
  - Largest files & heaviest folders
  - Exact BLAKE3 duplicate groups (1-click deduplicate)
  - Reclaimable space from stale ZIP bundles (direct link to Re-Pack)

### 4.6 Deferred Post-v1.0 UX & Transfer Polish
- **`Ctrl+Z` Undo Stack (`R18-06` follow-up):** In-session undo stack to revert recent Drive rename, move, and soft-trash actions.
- **Android Batch ZIP Tight Chunk-Level Cancel (`R18-15` follow-up):** Tighter mid-chunk `ctx.Err()` / `isCancelled` cancellation checks inside Android batch ZIP downloads so Pause/Cancel stops near-instantly without finishing the active chunk/file.

---

## Execution Checklist (Right Now)

- [ ] **Now**: Complete `AeroDrive v0.9.0-rc13` Master QA Test Pad & export Visual Report.
- [ ] **Next**: Fix any `rc13` bugs via Delta QA -> Tag **`v1.0.0 Core`**.
- [ ] **Then**: Kick off **`v1.1.0` (Bulletproof VFS Safety Net)** design & Antigravity implementation prompts.
