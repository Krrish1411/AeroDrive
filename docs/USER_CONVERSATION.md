# USER_CONVERSATION.md — AeroDrive Complete Ideation, Audit & Locked Decisions (v2)

> Complete end-to-end record of every requirement, technical Q&A, high-reasoning audit catch, rejected option, and final locked decision for **AeroDrive** (2026-12-19). Preserves full historical context for any future AI model or collaborator.

---

## Stage 1 — Initial Vision & Core Requirements (User)
- Build a personal **Telegram Drive** utilizing Telegram's unlimited storage via official Telegram API (`api_id`, `api_hash`) while strictly honoring Telegram API rate limits.
- **Performance & Hardware:** Superfast concurrent upload/download engines; **both upload and download routed through RAM so SSD has ZERO temporary wear** (downloads buffer in RAM and save sequentially cleanly without RAM overload).
- **VFS, Folders & `.zip` UX:**
  - Full Virtual File System (VFS) with folders, Categories (Documents, Photos, etc.), Storage Usage breakdown, and smooth 10,000+ file UI without hanging.
  - Multi-file upload asks user: Individual vs ZIP as folder.
  - Folder uploads stream live RAM chunks -> ZIP on the fly -> upload concurrently -> purge RAM immediately.
  - Individual files inside `.zip` archives MUST remain individually visible, downloadable, and previewable with thumbnails.
- **Telegram Backend & Reliability:** Private self-owned group/channel, message IDs linked in VFS, auto-backup, auto-purging of old backups, crash/power-cut resilience, cross-OS smooth UI.
- **Builder Profile:** Non-coder orchestrating AI models; requested thorough deep questioning before blueprint generation.

---

## Stage 2 — First Round Q&A & Locked Core Decisions
After reviewing official Telegram docs and an 8-point questionnaire, the user locked:
1. **Real `.zip` in Telegram:** Folder uploads MUST go to Telegram as real `.zip` files (no multi-file clutter), behaving like Virtual Folders inside AeroDrive with individual file download/preview/thumbnails.
2. **Dual Worker Mode:** Support both Single User Account (official-client-like parallel MTProto workers) AND Hybrid Bot Pool (user chooses; account safety mandatory in both).
3. **Normal Drive + Encrypted Vault:** Normal unencrypted drive + separate Encrypted Vault (2nd drive) using RAM AES encryption, mandatory **>= 10 char password** (>=1 number, >=1 symbol, >=1 lower, >=1 upper), and **24-word recovery phrase** for Vault only.
4. **Target OS & Cloud Builds (v1):** **No iOS** (no Apple license). Target **Android APK**, **Linux** (`.deb`, Arch `.pkg.tar.zst`, `.rpm`/Fedora, + **`AppImage` fallback** for older Ubuntu GTK issues), **Windows**, and **Local Browser UI + Local Engine** (for debugging & manual users). All built via **GitHub Actions CI** (zero local builds).
5. **RAM Ceiling & Concurrency:** Auto RAM zip/encrypt -> concurrent upload -> immediate RAM purge; default **256 MB** desktop cap (user-configurable).
6. **1.9 GB Split & Media Player:** Auto-split & auto-join at **1.9 GB** (free-account safe); feature-rich built-in player (Video, PDF, Images — not bare browser native) + **VLC direct stream link**.
7. **Sync, Mount & Crash-Safe VFS:** PC Folder Auto-Sync (Google Drive style) + Native OS Drive Mount + auto-backed-up, auto-purged crash-proof SQLite VFS.
8. **Stack & AI Token Workflow:** Rejected Python; requested Go vs Rust comparison; locked React + TypeScript + Tailwind CSS; workflow pairs **Gemini Neon** (Planner/Reviewer/Master Prompts) + **Gemini Helium** (Low-tier fast execution worker) with an upgraded `AGENTS.md` + `memory/` system.

---

## Stage 3 — Official Telegram Docs Audit, Go Lock & Deep Gap Resolution
### Verified Telegram Constraints & Stack Lock
- Exact **512 KB** (`524288` B) MTProto parts; `upload.saveBigFilePart` supports `file_total_parts = -1` for live RAM streaming; `FLOOD_WAIT_X` / `FLOOD_PREMIUM_WAIT_X`; `20 msgs/min` group commit cap (throttled to `1 msg / 3.2s`); MTProto Bots allow 2000 MB upload & unlimited download.
- **Go (Golang) locked over Rust** (`gotd/td`, `GOMEMLIMIT`, `sync.Pool`, fast CI, 3x–5x lower Helium token burn).
- **Memory Pack Upgraded:** Added `CONTRACTS.md`, `CURRENT_TASK.md`, `FEATURES_DONE.md`, strict line caps (`STATE.md <= 40`, `DO_NOT_BREAK.md <= 60`, `PROJECT_MAP.md <= 80`), <= 300-line source file cap, and upgraded `CHANGELOG.md` retention from 10 to **25 entries** (user request).

### Resolved Architectural Details
1. **VFS Sync:** Local WAL SQLite + 10s idle / 30s checkpoint debounced Delta Logs + compacted Snapshots (keep last 3, purge old deltas) + manual Pull/Push + Conflict Diff Modal.
2. **Telegram Structure:** 1 Private Supergroup with 4 Forum Topics (`#Normal-Drive`, `#Encrypted-Vault`, `#VFS-Index-Backups`, `#Thumbnails`).
3. **Immutable `.zip` Edits:** Virtual Overlay + user-configurable **Repack Threshold %** (default 30%, range 5–90%) + manual Repack.
4. **10 GB Folder `.zip`:** 100% live-streamed via `io.Pipe` (0-second wait) into independent standalone `<= 1.9 GB` `.zip` volumes (`STORE` for media, `DEFLATE` for text/code).
5. **Hybrid Smart Desktop Mount:** 0 MB idle RAM LRU cache (freed after 60s), read/stream/drag-drop/rename/delete, **25 MB in-place edit cap** (configurable 10–50 MB, refined from 50 MB), with **every-time bandwidth re-upload warning** + permanent disable toggle in Settings (refined from 2-time notice).
6. **Android v1 Scope:** No Native Mount; **64 MB default RAM cap** (user-configurable).
7. **Vault Mechanics:** Single `.vault` file per `<= 1.9 GB` volume (64 KB internal AES-256-GCM blocks for VLC seek), RAM Master Key (`memzero` on lock), configurable auto-lock (default 2 min + tab switch), Android `BIOMETRIC_STRONG` ONLY (no OS PIN) with short **`Password`** negative button (prevents overlap with under-display fingerprint sensors).
8. **Lookahead, Dedup, Trash & Brand:**
   - Replaced `n, n+1` example with **Adaptive Ring Buffer (`n..n+32` Desktop / `n..n+12` Android / 16-chunk VLC prefetch)**.
   - **BLAKE3 Deduplication (`ref_count`) STRICTLY for individual files ONLY** — zero folder/ZIP dedup (even optional removed per user input).
   - **30-Day Trash:** Soft delete preserves `ref_count`; permanent delete decrements `ref_count`; Telegram msg deleted ONLY at `ref_count == 0`.
   - **Cloud Thumbnail Packs:** 8–15 KB WebP thumbnails batched 50–100 into ~1 MB `.atp`/`.vatp` packs in `#Thumbnails` for instant cache-wipe / new-device recovery.
   - **Final App Name Locked:** **AeroDrive**.

---

## Stage 4 — High-Reasoning Architectural Audit (7 Major Traps Fixed & 5 Final Decisions)
Before locking v2 documentation, a deep high-reasoning pass uncovered and resolved **7 critical real-world engineering traps**:

1. **Vault Metadata Privacy Leak Fixed (Dual Isolated DBs + Fast Compression):**
   - Split into `normal_vfs.db` (local disk WAL) and **`vault_vfs.db`** (AES-256-GCM encrypted `.vdb` on disk & Telegram, decrypted strictly into Go RAM **`:memory:` SQLite** while unlocked, wiped on lock).
   - Added in-memory **`VACUUM` + Pure-Go Zstd (`klauspost/compress/zstd`)** compression (70–80% DB shrink in < 100 ms) per user request for smallest & fastest DB size.
2. **Multi-Bot MTProto `access_hash` / `file_reference` Bug Fixed:**
   - Removed shared `access_hash`/`file_reference` columns from SQLite `blobs` table; stored permanent `(channel_id, topic_id, message_id)` only. Each User/Bot worker resolves & caches its own reference in RAM (`WorkerRefCache` + `singleflight` refresh).
3. **Browser Mode & Android Upload Intake Fixed:**
   - Added 3 zero-SSD upload intakes feeding the same RAM ring-buffer: Desktop native `local_paths`, Browser streaming `POST /transfers/upload-stream` (never `ParseMultipartForm`), and Android Kotlin `SAFBridge` loopback pipe.
4. **Zero-Bloat Video/PDF Thumbnails Fixed:**
   - Pure Go in-RAM WebP for Images; frontend hardware `<video>` + `pdf.js` `<canvas>` 50ms capture for App UI uploads; optional system `ffmpeg` RAM pipe + lazy first-open capture for background PC-Sync (zero 80 MB binary bloat!).
5. **Pure-Go Linux Mount & Android 14/15/16 Compliance Fixed:**
   - Upgraded Linux mount to **100% Pure-Go `hanwen/go-fuse/v2` (`CGO_ENABLED=0`)**; Windows keeps dynamic `cgofuse` WinFsp.
   - Android packages Go ARM64 core as `jniLibs/arm64-v8a/libaerodrive.so` (`extractNativeLibs="true"`), runs under `foregroundServiceType="dataSync"` auto-stopped when idle (respects Android 15 6h/day quota), with edge-to-edge notch insets & R8 keep rules.
6. **Interrupted Download Resume (Zero Temp Files) Fixed:**
   - Tracks `local_transfer_jobs.flushed_bytes` sequentially in SQLite WAL; reconnect seeks directly in destination file to aligned 512 KB boundary and resumes cleanly.
7. **`> 20` Files Auto-ZIP Rule Locked (Rate-Limit Wall Protection):**
   - User decided strictly: **`> 20` files automatically bundle into a seekable `.zip` virtual folder** with clear notice (preventing 27-minute waits on Telegram's 20 msgs/min wall).

### Final 5 User Decisions Locked for v2
1. **Dual DB + Fast Zstd Compression:** Confirmed — separate encrypted RAM `:memory:` `vault_vfs.db` + `VACUUM`/Zstd compression.
2. **Credentials & Login:** Zero shared developer `api_id`/`api_hash` (NO GitHub Secrets for Telegram API keys — user wants zero cross-user ban risk); 3-step guided `my.telegram.org` onboarding, OS-native encrypted storage at rest, plus **Phone+OTP+2FA** AND **QR Code Login**. *(GitHub Secrets used ONLY for Android APK signing keystore.)*
3. **Linux AppImage & Smart GPU Guard:** Dropped auto-Chrome `--app` idea; kept `.deb`/`.rpm`/Arch/`AppImage` + manual `--browser`. Per user's caution about blindly disabling GPU (`WEBKIT_DISABLE_DMABUF_RENDERER=1`), upgraded `AppRun` to **smart conditional detection** (only enables on risky NVIDIA+Wayland / missing `/dev/dri` / explicit `--safe-gpu`, never degrades healthy Intel/AMD GPUs, always respects env override).
4. **Local-Only Bot Tokens (Option A ONLY):** User strictly chose **Local QR Code + Password-Protected `.aeroconfig` Export/Import ONLY** — zero cloud sync of bot tokens to Telegram.
5. **Rich Media Player & Offline Read-Only Mode:** Locked both — Video player gets **1-click VLC/External Player fallback** for unsupported MKV/HEVC/AC3, **Resume Playback Position**, and **External `.srt`/`.vtt` Subtitles**; plus full **Offline Read-Only Mode** for browsing, searching, and cached thumbnails without internet.

---

## Stage 5 — Final v2 Delivery
Packaged all 12 upgraded, deeply detailed v2 documentation & AI-memory files inside `v2/` within **`AeroDrive-Docs-Pack-v2.zip`**, verified line caps, ZIP integrity, and full alignment across every document.
