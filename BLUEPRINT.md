# BLUEPRINT.md — AeroDrive Exhaustive Technical Architecture & Engineering Bible (v2.0)

> **Project Name:** AeroDrive  
> **Subtitle:** Zero-SSD-Wear, RAM-First, High-Speed Telegram Cloud Drive & Zero-Knowledge Encrypted Vault  
> **Revision:** `v2.0` (High-Reasoning Deep Audit Complete — 2026-12-19)  
> **Primary Audience:** Gemini Neon (System Architect & Diff Reviewer), Human Technical Reviewers, and Deep Module Reference  
> **Execution Partner:** Gemini Helium (Fast Worker — reads `AGENTS.md` + `memory/CURRENT_TASK.md` + `memory/CONTRACTS.md`, NOT this full file)

---

## MASTER TABLE OF CONTENTS

- [I. System Philosophy, Product Scope & Non-Negotiable Engineering Laws](#i-system-philosophy-product-scope--non-negotiable-engineering-laws)
- [II. Global System Topology, Process Lifecycle & Security Perimeter](#ii-global-system-topology-process-lifecycle--security-perimeter)
- [III. User-Owned Credentials, Encrypted Local Vault Storage & QR/OTP Auth](#iii-user-owned-credentials-encrypted-local-vault-storage--qrotp-auth)
- [IV. Telegram MTProto Engine, Multi-Bot Pool, Per-Worker Reference Cache & Rate-Limit Defense](#iv-telegram-mtproto-engine-multi-bot-pool-per-worker-reference-cache--rate-limit-defense)
- [V. Bounded RAM-First Adaptive Ring-Buffer Pipeline (3 Upload Intakes, Download Resume & VLC Prefetch)](#v-bounded-ram-first-adaptive-ring-buffer-pipeline-3-upload-intakes-download-resume--vlc-prefetch)
- [VI. Live-Streamed Seekable `.zip` Packaging, `> 20` Auto-ZIP Rule & 1.9 GB Volume Splitting](#vi-live-streamed-seekable-zip-packaging--20-auto-zip-rule--19-gb-volume-splitting)
- [VII. Zero-Knowledge Encrypted Vault: Key Hierarchy, `.vault` Binary Format & RAM `:memory:` DB](#vii-zero-knowledge-encrypted-vault-key-hierarchy-vault-binary-format--ram-memory-db)
- [VIII. Zero-Bloat Client-Assisted Thumbnail Engine & `.atp`/`.vatp` Cloud Packs](#viii-zero-bloat-client-assisted-thumbnail-engine--atpvatp-cloud-packs)
- [IX. Dual SQLite VFS Architecture, Fast `VACUUM`+Zstd Compression, Individual BLAKE3 Dedup & 30-Day Trash](#ix-dual-sqlite-vfs-architecture-fast-vacuumzstd-compression-individual-blake3-dedup--30-day-trash)
- [X. Crash-Proof Debounced Delta + Snapshot Cloud Sync & Multi-Device Conflict Diff Engine](#x-crash-proof-debounced-delta--snapshot-cloud-sync--multi-device-conflict-diff-engine)
- [XI. Virtual Overlay Edits & Zero-SSD-Wear Dead-Byte Archive Repacking](#xi-virtual-overlay-edits--zero-ssd-wear-dead-byte-archive-repacking)
- [XII. Local-Only Bot Token & Config Portability (QR Code & Encrypted `.aeroconfig`)](#xii-local-only-bot-token--config-portability-qr-code--encrypted-aeroconfig)
- [XIII. Hybrid Smart Desktop Drive Mount (Pure-Go Linux `go-fuse/v2` & Dynamic Windows WinFsp)](#xiii-hybrid-smart-desktop-drive-mount-pure-go-linux-go-fusev2--dynamic-windows-winfsp)
- [XIV. PC Folder Auto-Sync (`fsnotify`) & Android SAF Auto-Sync](#xiv-pc-folder-auto-sync-fsnotify--android-saf-auto-sync)
- [XV. Local HTTP/WebSocket API, VLC Byte-Range Media Streamer & Error Code Catalog](#xv-local-httpwebsocket-api-vlc-byte-range-media-streamer--error-code-catalog)
- [XVI. Frontend SPA Architecture (React 19 + TS + Tailwind, 10k+ Virtualized Grid, Rich Player, Offline Mode)](#xvi-frontend-spa-architecture-react-19--ts--tailwind-10k-virtualized-grid-rich-player-offline-mode)
- [XVII. Android 14/15/16 Architecture (Capacitor, `libaerodrive.so`, `dataSync` Service, `BIOMETRIC_STRONG`)](#xvii-android-141516-architecture-capacitor-libaerodriveso-datasync-service-biometric_strong)
- [XVIII. Linux Packaging, Smart Conditional AppImage GPU Guard & GitHub Actions CI/CD Matrix](#xviii-linux-packaging-smart-conditional-appimage-gpu-guard--github-actions-cicd-matrix)
- [XIX. Comprehensive Failure Mode, Disaster Recovery & Edge-Case Matrix](#xix-comprehensive-failure-mode-disaster-recovery--edge-case-matrix)
- [XX. Verification Strategy, Stress Tests, Benchmarks & Phase-by-Phase Execution Plan](#xx-verification-strategy-stress-tests-benchmarks--phase-by-phase-execution-plan)

---

# I. SYSTEM PHILOSOPHY, PRODUCT SCOPE & NON-NEGOTIABLE ENGINEERING LAWS

## 1.1 The Core Problem AeroDrive Solves
Conventional Telegram drive utilities fail at scale in six predictable ways:
1. **SSD Wear & Disk Thrashing:** They compress folders into temporary `.zip` files on SSD, encrypt into temporary `.enc` files on SSD, download into `.part` temp files, and leave gigabytes of write amplification on laptops and mobile flash storage.
2. **Account Bans & `FLOOD_WAIT` Storms:** They upload hundreds of small files individually without throttling `messages.sendMedia` (breaching Telegram's 20 messages/minute group limit) or brute-retry `FLOOD_WAIT_X` errors.
3. **Multi-Bot Reference Failures:** They store a single `access_hash` / `file_reference` from the main user account and pass it to bot workers, causing immediate `FILE_REFERENCE_INVALID` / `LOCATION_INVALID` failures.
4. **Metadata Privacy Leaks:** They encrypt file payloads while leaving folder names, file names, sizes, and timestamps in an unencrypted SQLite index uploaded to Telegram.
5. **UI Freeze on Large Libraries:** They render thousands of DOM elements or fetch original media to display thumbnails, freezing browsers and Android WebViews above 1,000 items.
6. **Platform Fragility:** They depend on heavy Python runtimes, broken CGO cross-compiles, bundled 80 MB `ffmpeg` binaries, or hardcoded Linux GPU flags that break either older Ubuntu or modern Wayland GPUs.

AeroDrive is architected from day zero in **Pure Go + React/TypeScript/Tailwind** to eliminate all six failure classes simultaneously.

## 1.2 The 15 Hard Engineering Laws (Invariants)
Every line of code, every PR review, and every AI worker task MUST satisfy these laws:

| Law # | Name | Exact Mathematical / Technical Requirement |
| :--- | :--- | :--- |
| **L01** | **Zero SSD Temp Wear** | ZERO `.tmp`, `.part`, staging `.zip`, staging `.vault`, or SQLite disk temp files (`PRAGMA temp_store=MEMORY`). Downloads write ONLY to their final user-chosen path sequentially. |
| **L02** | **Hard Bounded RAM Cap** | Desktop default **256 MB** (64–2048 MB), Android default **64 MB** (32–512 MB). Enforced by `debug.SetMemoryLimit(0.85 * Cap)` + bounded `sync.Pool` semaphore. |
| **L03** | **Exact MTProto Chunking** | Every chunk transferred to/from Telegram MUST be exact **512 KB (`524,288` bytes)** aligned (`part_size % 1024 == 0` and `524288 % part_size == 0`), except the final remainder chunk. |
| **L04** | **Adaptive Lookahead** | Pipeline MUST keep **`n..n+32` chunks** (16 MB) pre-staged on Desktop, **`n..n+12` chunks** (6 MB) on Android, and **16 chunks** (8 MB) forward prefetch on VLC/video streaming. |
| **L05** | **1.9 GB Free-Tier Split** | Every single file or `.zip` volume MUST split strictly at **`<= 1.90 GB`** (`1,992,294,400` bytes = 3,800 parts) — safely below Telegram Free's 4,000-part (2000 MiB) ceiling. |
| **L06** | **`> 20` Files Auto-ZIP** | `<= 20` multi-file upload prompts Individual vs `.zip`; `> 20` files AUTOMATICALLY bundles into a live-streamed seekable `.zip` virtual folder with user notice. |
| **L07** | **Strict Flood Defense** | On `FLOOD_WAIT_X` or `FLOOD_PREMIUM_WAIT_X`, affected worker sleeps exact `X + 1s`. Global `sendMedia` queue strictly enforces `<= 1 commit / 3.2 seconds` (< 20 msgs/min). |
| **L08** | **Per-Worker MTProto Refs** | SQLite stores ONLY permanent `(channel_id, topic_id, message_id)`. Each User/Bot worker resolves and caches its own `(file_id, access_hash, file_reference)` in RAM. |
| **L09** | **Dual Isolated VFS DBs** | `normal_vfs.db` runs on disk (WAL). `vault_vfs.db` stays AES-256-GCM + Zstd encrypted (`.vdb`) on disk/cloud and decrypts ONLY into Go RAM `:memory:` SQLite while unlocked. |
| **L10** | **Vault Zero-Leakage** | 256-bit Master Key exists ONLY in Go RAM (`memzero` on lock). Single `.vault` file per `<= 1.9 GB` volume with internal 64 KB AES-256-GCM blocks. Password >= 10 chars (U/L/Digit/Sym, Argon2id) + 24-word BIP-39 phrase. |
| **L11** | **User-Owned Local Creds** | Zero hardcoded or GitHub-Secret Telegram `api_id`/`api_hash`. Encrypted locally via OS secure store. Bot tokens stay 100% local (transfer ONLY via local QR / `.aeroconfig`). |
| **L12** | **Individual-Only Dedup** | BLAKE3 deduplication (`ref_count`) applies STRICTLY to individual files ONLY (never folder `.zip`s). Normal and Vault namespaces remain strictly isolated. |
| **L13** | **30-Day Safe Trash** | Soft-delete NEVER decrements `ref_count`. Permanent delete / 30-day expiry decrements `ref_count`; Telegram message deleted ONLY when `ref_count == 0`. |
| **L14** | **Desktop-Only Smart Mount** | Native mount runs ONLY on Desktop (Linux Pure-Go `hanwen/go-fuse/v2`, Windows dynamic WinFsp). Idle LRU RAM = 0 MB. In-place edit cap = 25 MB (10–50 MB) with every-time warning toggleable off in Settings. |
| **L15** | **AI Maintainability Cap** | Every source file (`.go`, `.ts`, `.tsx`, `.kt`) MUST stay **<= 300 lines** (target <= 250 lines), enforced in GitHub Actions CI. |

## 1.3 Complete v1 Platform Distribution Matrix
| Platform | Packaging Artifacts | Core Binary Type | UI Host | Native Mount | RAM Cap Default |
| :--- | :--- | :--- | :--- | :--- | :--- |
| **Linux (Debian/Ubuntu)** | `.deb` | Pure Go (`CGO_ENABLED=0`) | Wails (WebKitGTK) | Pure-Go `go-fuse/v2` | 256 MB |
| **Linux (Fedora/RHEL)** | `.rpm` | Pure Go (`CGO_ENABLED=0`) | Wails (WebKitGTK) | Pure-Go `go-fuse/v2` | 256 MB |
| **Linux (Arch/Manjaro)** | `.pkg.tar.zst` | Pure Go (`CGO_ENABLED=0`) | Wails (WebKitGTK) | Pure-Go `go-fuse/v2` | 256 MB |
| **Linux (Universal Fallback)** | `.AppImage` | Pure Go (`CGO_ENABLED=0`) | Wails + Smart GPU `AppRun` | Pure-Go `go-fuse/v2` | 256 MB |
| **Windows 10/11 (x64)** | `.exe` Setup + `.zip` | Go + Optional Dynamic WinFsp | Wails (WebView2) | `cgofuse` (WinFsp) | 256 MB |
| **Local Browser Mode (All OS)** | `aerodrive-server` / `--browser` | Pure Go (`CGO_ENABLED=0`) | User's Chrome/Firefox (`127.0.0.1`) | Optional CLI flag | 256 MB |
| **Android 10–16 (ARM64)** | Signed `.apk` (no debug/unsigned on release tags) | `libaerodrive.so` (`GOOS=android GOARCH=arm64`) | Capacitor WebView | **Disabled** | **64 MB** |
| **iOS** | **Excluded (No Apple License)** | — | — | — | — |

---

# II. GLOBAL SYSTEM TOPOLOGY, PROCESS LIFECYCLE & SECURITY PERIMETER

## 2.1 End-to-End Component Diagram
```text
+======================================================================================+
|                           PRESENTATION LAYER (Single React SPA)                      |
|  [Wails Desktop WebView]  |  [Local Browser 127.0.0.1]  |  [Android Capacitor View]  |
|  - @tanstack/react-virtual (10,000+ items @ 60 FPS)     |  - Offline Read-Only UI    |
|  - Hardware <video> + pdf.js RAM Thumbnail Capture      |  - Rich Video/PDF/Img View |
+=========================================+============================================+
                                          | Loopback HTTP REST + Stream Upload + WS
                                          | Auth: X-Aero-Token (per-launch 256-bit)
+=========================================v============================================+
|                         AERODRIVE GO CORE ENGINE (Single Binary)                     |
|                                                                                      |
|  +-------------------------+   +------------------------+   +---------------------+  |
|  |       core/api          |   |   core/vfs (Dual DB)   |   |    core/syncer      |  |
|  | - REST Controllers      |<->| 1) normal_vfs.db (WAL) |<->| - VACUUM + Zstd     |  |
|  | - 3 Upload Intake Pipes |   | 2) vault_vfs.db        |   | - 10s/30s Debounce  |  |
|  | - WebSocket Hub         |   |    (:memory: RAM only, |   | - Delta + Snapshot  |  |
|  | - VLC HTTP Range Server |   |     AES-GCM .vdb disk) |   | - Conflict Diff     |  |
|  +------------+------------+   +-----------+------------+   +---------------------+  |
|               |                            |                                         |
|               v                            v                                         |
|  +------------+----------------------------+--------------------------------------+  |
|  |                  core/pipeline (Bounded Zero-SSD RAM Engine)                   |  |
|  |  - GOMEMLIMIT (0.85 * Cap) + Fixed 512 KB sync.Pool + Global Buffer Semaphore  |  |
|  |  - Adaptive Ring Buffers: n..n+32 (Desktop) / n..n+12 (Android) / 16 VLC Seek  |  |
|  |  - Interrupted Download Resume (local_transfer_jobs.flushed_bytes Seek)        |  |
|  +------+---------------------------+----------------------------+----------------+  |
|         |                           |                            |                   |
|         v                           v                            v                   |
|  +------+--------------+   +--------+-------------+   +----------+----------------+  |
|  |    core/archive     |   |      core/vault      |   |       core/thumbs         |  |
|  | - Live io.Pipe ZIP  |   | - RAM [32]byte MK    |   | - Pure-Go Image WebP RAM  |  |
|  | - STORE / DEFLATE   |   | - Argon2id + BIP-39  |   | - Client Video/PDF WebP   |  |
|  | - <= 1.9GB Splitter |   | - 64KB AES-256-GCM   |   | - ~1MB .atp/.vatp Packs   |  |
|  | - > 20 Auto-ZIP     |   | - memzero Auto-Lock  |   | - Instant Cache Rebuild   |  |
|  +---------------------+   +----------------------+   +---------------------------+  |
|                                      |                                               |
|  +-----------------------------------v--------------------------------------------+  |
|  |                 core/telegram (MTProto Layer via gotd/td)                      |  |
|  |  - User Auth (Phone+OTP+2FA + QR Login)  |  - Hybrid Bot Pool (5-10 MTProto)   |  |
|  |  - Per-Worker RAM Reference Cache (channel_id, msg_id -> access_hash/file_ref) |  |
|  |  - Global FLOOD_WAIT Adaptive Limiter    |  - 3.2s Global sendMedia FIFO Queue |  |
|  +-----------------------------------+--------------------------------------------+  |
|                                      |                                               |
|  +------------------------+   +------v----------------+   +-----------------------+  |
|  |   core/mount (Desk)    |   |     core/pcsync       |   |     core/config       |  |
|  | - Linux go-fuse/v2     |   | - Desktop fsnotify    |   | - OS Secure Store     |  |
|  | - Win cgofuse (WinFsp) |   | - Android SAF Pipe    |   | - Local QR/.aeroconfig|  |
|  | - 0-Idle LRU, 25MB cap |   | - .aeroignore Filter  |   | - ZERO Cloud Bot Sync |  |
|  +------------------------+   +-----------------------+   +-----------------------+  |
+======================================+===============================================+
                                       | MTProto (Encrypted TLS / AES-256-IGE)
+======================================v===============================================+
|                 TELEGRAM PRIVATE SUPERGROUP (Forum Topics Enabled)                   |
|  [#Normal-Drive]  |  [#Encrypted-Vault]  |  [#VFS-Index-Backups]  |  [#Thumbnails]   |
+======================================================================================+
```

## 2.2 Process Startup, Single-Instance Lock & Shutdown Sequence
### Startup Sequence (Deterministic, < 300 ms Cold Boot)
1. **Parse CLI Flags:** `--data-dir`, `--port` (default `18490`), `--browser` (headless browser mode), `--safe-gpu` (Linux GPU fallback), `--android-mode` (64 MB default RAM cap, disables mount).
2. **Single-Instance File Lock:** Acquire exclusive OS lock on `<data_dir>/aerodrive.lock` (`flock` on Linux/Android, `LockFileEx` on Windows). Prevents two processes corrupting `normal_vfs.db` or duplicating MTProto sessions (`AUTH_KEY_DUPLICATED`).
3. **Load Config & Set RAM Ceiling:** Read `<data_dir>/config.json`, apply `debug.SetMemoryLimit(int64(cfg.RAMCapMB) * 1024 * 1024 * 85 / 100)`, initialize fixed 512 KB `sync.Pool` and global chunk semaphore.
4. **Unlock Local Credential Store:** Load OS-encrypted `api_id`, `api_hash`, MTProto user session, and local-only bot tokens into RAM. (If missing, enter `NEEDS_ONBOARDING` state.)
5. **Open `normal_vfs.db` (WAL Mode):** Run idempotent forward-only SQLite migrations (`PRAGMA user_version`). **Do NOT open `vault_vfs.vdb` yet** — Vault stays locked and encrypted until explicit user unlock.
6. **Generate Per-Launch API Token:** Generate 32 random bytes (`crypto/rand`) -> 64-char hex `X-Aero-Token`. Bind HTTP/WebSocket server strictly on `127.0.0.1:<port>` (never `0.0.0.0`).
7. **Non-Blocking Network & MTProto Connect:**
   - Immediately mark API server ready so UI renders in **< 200 ms** (works immediately in **Offline Read-Only Mode** even without internet!).
   - In background goroutine, connect `gotd/td` user session (and bot sessions if `bot_pool` active).
   - Once connected, trigger non-blocking VFS Startup Reconciliation (`core/syncer`) and Trash 30-day expiry reaper.

### Graceful Shutdown Sequence (Crash-Resilient)
1. Signal all active upload/download contexts (`cancel()`) — flush any completed in-memory download chunks and record exact `local_transfer_jobs.flushed_bytes` so downloads resume cleanly on next launch.
2. If Vault is unlocked:
   - Serialize `:memory:` `vault_vfs.db` -> `VACUUM` -> Zstd compress -> AES-256-GCM encrypt -> atomic rename (`vault_vfs.vdb.new` -> `vault_vfs.vdb`).
   - If online, push final Vault delta/snapshot to `#VFS-Index-Backups` (max 4s timeout).
   - Close `:memory:` Vault DB and `memzero` the 256-bit Master Key.
3. If `normal_vfs.db` has unsynced `delta_log` rows and online: push final Zstd delta/snapshot (max 4s timeout).
4. Unmount Desktop FUSE drive cleanly (`Unmount()`).
5. Run `PRAGMA wal_checkpoint(TRUNCATE);` on `normal_vfs.db`, close SQLite, disconnect MTProto gracefully, release `aerodrive.lock`.

## 2.3 Security Perimeter & Loopback Hardening
- **No Remote Listening:** Core binds exclusively to `127.0.0.1` (IPv4 loopback). Zero LAN exposure.
- **Anti-CSRF / Anti-DNS-Rebinding:**
  - Every request checks `Host` header strictly matches `127.0.0.1:<port>` or `localhost:<port>`.
  - Every REST request requires `X-Aero-Token` header (cannot be forged cross-origin because CORS rejects non-matching origins).
  - WebSocket upgrades validate `?token=<X-Aero-Token>` AND `Origin` header.
- **Browser Mode Token Delivery:** When user launches `aerodrive --browser`, Core opens default browser to `http://127.0.0.1:<port>/#auth=<token>` (URL fragment `#` is never sent over network or logged by proxies; React immediately moves it into JS memory state and calls `history.replaceState({}, "", "/")` to scrub the URL bar).

---

# III. USER-OWNED CREDENTIALS, ENCRYPTED LOCAL VAULT STORAGE & QR/OTP AUTH

## 3.1 Zero Developer Keys Policy (Why No GitHub Secrets for Telegram API)
- AeroDrive NEVER ships a shared developer `api_id` or `api_hash` in source code, binaries, or GitHub Actions Secrets.
- **Reason:** If a shared `api_id` is abused by a single third-party user, Telegram revokes that `api_id` globally, bricking every AeroDrive installation.
- **Guided 3-Step In-App Onboarding:**
  1. **Step 1 — Plain-Language Trust Card:** Explains clearly: *"Your Telegram API ID & Hash act like your own personal key directly between YOUR device and Telegram's official servers. AeroDrive has zero central servers — your keys are encrypted on your device and never leave it."*
  2. **Step 2 — Direct Guided Setup:** Opens `https://my.telegram.org` with exact 3-click visual walkthrough (`API development tools` -> App title `AeroDrive` -> copy `App api_id` and `App api_hash`).
  3. **Step 3 — Validate & Encrypt:** Validates numeric `api_id` and 32-hex `api_hash` format, encrypts immediately into OS Secure Store.

## 3.2 OS-Native Encrypted Credential Storage (`core/config/credstore.go`)
Sensitive local artifacts (`api_id`, `api_hash`, MTProto user session key, local-only bot tokens) are NEVER stored in plaintext `.env` or `.json` files:

```go
type CredentialStore interface {
    SaveSecret(key string, plaintext []byte) error
    LoadSecret(key string) ([]byte, error)
    DeleteSecret(key string) error
}
```

| OS | Encryption Backend | Mechanism |
| :--- | :--- | :--- |
| **Windows** | **Windows DPAPI** (`CryptProtectData` with `CRYPTPROTECT_UI_FORBIDDEN`) | Tied to current Windows user logon credentials; encrypted blobs saved in `%APPDATA%\AeroDrive\secrets.bin`. |
| **Linux** | **Secret Service (D-Bus GNOME Keyring / KWallet)** with fallback to **Machine-Bound AES-256-GCM** | Primary: stores master wrap key in OS Keyring. Fallback (headless/minimal Linux without keyring): derives wrap key via HKDF-SHA256 from `/etc/machine-id` + random salt stored with `0600` file permissions in `~/.config/aerodrive/secrets.bin`. |
| **Android** | **Android Hardware KeyStore (`AES/GCM/NoPadding`)** | Hardware-backed key encrypts credentials stored in app-private `noBackupFilesDir` (`0600`, excluded from Android cloud backup via `android:allowBackup="false"`). |

## 3.3 Dual Login Flows (Phone+OTP+2FA & Desktop/Browser QR Login)
1. **Phone + OTP + Optional 2FA Cloud Password:**
   - `gotd/td` `auth.sendCode` -> user enters 5-digit Telegram app/SMS OTP -> `auth.signIn`.
   - If Telegram returns `SESSION_PASSWORD_NEEDED`, UI prompts for user's Telegram 2FA Cloud Password -> `auth.checkPassword` (SRP protocol handled natively by `gotd/td`).
2. **QR Code Login (Desktop & Browser Mode):**
   - Uses `gotd/td` `qrlogin.NewQR(client.API(), apiID, apiHash, qrlogin.OnLoginToken(dispatcher))`.
   - Backend generates `tg://login?token=<base64url>` and pushes to UI (`POST /auth/login/qr/start`).
   - UI renders crisp SVG QR code with 30-second auto-refresh countdown; user scans from Telegram Mobile (`Settings -> Devices -> Link Desktop Device`).
   - If account has 2FA enabled, transitions smoothly to the 2FA password step.

## 3.4 Automatic Supergroup & 4-Topic Bootstrap (`core/telegram/bootstrap.go`)
On first login (or fresh device install):
1. Scan user's dialogs (`messages.getDialogs`) for an existing Private Supergroup with AeroDrive signature tag in its `About` description: `[AeroDrive-v2-Storage]` (allows instant zero-config discovery on new PC/Android!).
2. If not found, create Private Supergroup (`channels.createChannel(megagroup=true, title="AeroDrive Storage")`), set description `[AeroDrive-v2-Storage] Do not delete — Managed by AeroDrive`, and enable Forum mode (`channels.toggleForum(enabled=true)`).
3. Create/locate exact 4 Forum Topics (`channels.createForumTopic`):
   - `#Normal-Drive` (icon color blue)
   - `#Encrypted-Vault` (icon color purple)
   - `#VFS-Index-Backups` (icon color green)
   - `#Thumbnails` (icon color yellow)
4. Persist `supergroup_id` and all 4 `topic_id`s in `normal_vfs.db` `meta` table.

---

# IV. TELEGRAM MTPROTO ENGINE, MULTI-BOT POOL, PER-WORKER REFERENCE CACHE & RATE-LIMIT DEFENSE

## 4.1 Official Telegram MTProto Specifications (Hard Rules)
1. **Exact Chunk Size:** `524,288` bytes (512 KB). Satisfies `part_size % 1024 == 0` and `524288 % part_size == 0`.
2. **Max Parts per File (Free Tier):** `4000` parts (`2000 MiB` = `2,097,152,000` bytes). AeroDrive caps every upload volume at **`3800` parts (`1900 MiB` = `1,992,294,400` bytes)** leaving a 100 MiB buffer for ZIP Central Directory footers and AES-GCM tags.
3. **Streaming Unknown-Length Upload:** `upload.saveBigFilePart(file_id, file_part, -1, bytes)` supports streaming chunks without knowing total part count ahead of time. Final commit uses `InputFileBig{ID: file_id, Parts: total_parts, Name: filename}`.
4. **Uncommitted Part Lifetime:** Telegram garbage-collects uncommitted uploaded parts after a few hours. If a paused upload sits > 90 min and `sendMedia` returns `FILE_PART_X_MISSING`, AeroDrive catches the part index and re-uploads cleanly (or restarts the uncommitted volume).
5. **Group/Channel Message Rate Cap:** Strictly **20 messages per minute** per group/channel across ALL accounts and bots combined. AeroDrive enforces a global FIFO `sendMedia` pace of **1 message every 3.2 seconds** (~18.75 msgs/min — permanent safety margin!).

## 4.2 Dual Worker Pool Design (Single Account vs Hybrid Bot Pool)
### Mode A: Single User Account (`worker_mode = "single"`)
- Uses user's MTProto session with `gotd/td` DC connection pooling (`4` workers default, max `6`, configurable).
- Mirrors official Telegram Desktop's parallel upload/download behavior for maximum account safety.

### Mode B: Hybrid Bot Pool (`worker_mode = "bot_pool"`)
- User adds 5–10 Bot Tokens from `@BotFather`.
- AeroDrive validates each token via MTProto (`client.Auth().Bot(ctx, token)`), promotes each bot to Admin in the Private Supergroup (permissions: `PostMessages`, `DeleteMessages`, `ManageTopics`), and adds them to the `WorkerPool`.
- **Why MTProto Bot Auth (NOT HTTP Bot API):**
  - HTTP Bot API caps uploads at 50 MB and downloads at 20 MB.
  - **MTProto Bot Auth** allows EVERY bot to upload **2,000 MB** and download **unlimited sizes** directly over MTProto DC sockets!
- **Crucial MTProto Upload Ownership Rule:** All 512 KB parts belonging to a single `file_id` MUST be uploaded AND committed via `messages.sendMedia` by the **EXACT SAME session (same Bot or User)**.
  - **Upload Parallelism:** Volume/file-level parallelism across bots (Bot 1 uploads `vol1.zip` across 3 DC sockets, Bot 2 uploads `vol2.zip` across 3 DC sockets, Bot 3 uploads `Movie.part1`, etc.) -> linear speed scaling!
  - **Download & Streaming Parallelism:** ANY admin bot in the Supergroup can read ANY byte range of ANY message in parallel! A single 1.9 GB download or VLC seek fans out chunks `n..n+31` across ALL 10 bots simultaneously -> saturates 500 Mbps+ fiber links effortlessly!

## 4.3 Per-Worker MTProto Reference Cache (The Multi-Bot Bug Fix)
> **Critical Telegram Rule:** A `file_reference` and `access_hash` returned by `channels.getMessages` for User Account #0 is cryptographically bound to Session #0. Passing it to Bot #3 causes `FILE_REFERENCE_INVALID` or `LOCATION_INVALID`!

### Solution Architecture (`core/telegram/refcache.go`)
- SQLite `blobs` table stores **ONLY permanent, session-independent coordinates**: `(channel_id, topic_id, message_id)`.
- Every worker (`workerID = "user"` or `"bot:<bot_id>"`) owns a private in-memory LRU cache:

```go
type ResolvedFileLoc struct {
    FileID        int64
    AccessHash    int64
    FileReference []byte
    DCID          int
    ResolvedAt    time.Time
}

type WorkerRefCache struct {
    mu      sync.RWMutex
    entries map[string]*ResolvedFileLoc // key: fmt.Sprintf("%d:%d", channelID, messageID)
    maxSize int                         // 2048 entries Desktop / 512 Android
}
```

### Resolution & Auto-Refresh Flow
1. Worker `W` needs to fetch byte range `[offset, offset+524288)` from `(channel_id, message_id)`.
2. Check `W.refCache.Get(channel_id, message_id)`.
3. **Cache Miss (or age > 45 min):** Worker `W` calls `channels.getMessages(channel_id, [message_id])` using **its own MTProto session** (batched up to 50 message IDs when fetching multiple files/packs!). Extracts its own `(FileID, AccessHash, FileReference, DCID)` and caches it.
4. **Runtime `FILE_REFERENCE_EXPIRED`:** If `upload.getFile` returns `FILE_REFERENCE_EXPIRED` (RPC error 400), Worker `W` uses `singleflight.Group` (deduplicating concurrent refreshes for the same message), re-fetches via `channels.getMessages`, updates `W.refCache`, and retries the exact chunk transparently (max 2 retries).
5. **Bot Rotation Resilience:** Even if the user revokes/deletes Bot #1..#5 next year and adds new Bots #6..#10, ZERO SQLite migration is needed — new bots resolve every existing message seamlessly from `(channel_id, message_id)`.

## 4.4 Global Adaptive `FLOOD_WAIT` Coordinator & `sendMedia` FIFO Queue
```go
type WorkerHealth struct {
    WorkerID       string
    BlockedUntil   time.Time
    ConsecFloods   int
    ActiveConns    int
    MaxConns       int
}

type RateCoordinator struct {
    mu              sync.Mutex
    workers         map[string]*WorkerHealth
    sendMediaTicker *time.Ticker // Strict 3200ms interval across ALL sessions
    sendMediaQueue  chan SendMediaJob
}
```
- **Exact Cooldown Enforcement:** On `FLOOD_WAIT_X` or `FLOOD_PREMIUM_WAIT_X` (parsed via `tgerr.AsFloodWait(err)`):
  1. Set `worker.BlockedUntil = time.Now().Add(time.Duration(X+1) * time.Second)`.
  2. Emit WebSocket event `transfer.flood_wait` with `{worker_id, wait_sec: X+1, resume_at}`.
  3. Immediately route pending work to other healthy bots in the pool (for downloads or new volumes).
  4. If in Single Account mode and 2 floods happen within 5 minutes, decrement `ActiveConns` by 1 (floor `2`) and gradually restore after 15 clean minutes.
- **Global `sendMedia` Commit Pacer:** Every completed file, `.zip` volume, `.atp` thumbnail pack, and VFS delta upload submits its final `messages.sendMedia` call through ONE shared channel paced strictly at `3.2s` intervals. Raw `upload.saveBigFilePart` calls run concurrently at full wire speed without hitting the `sendMedia` queue!

---

# V. BOUNDED RAM-FIRST ADAPTIVE RING-BUFFER PIPELINE (3 UPLOAD INTAKES, DOWNLOAD RESUME & VLC PREFETCH)

## 5.1 Mathematical Memory Budget & Backpressure Engine
To strictly enforce **256 MB Desktop** and **64 MB Android** caps without OOM kills or GC thrashing:

```text
TotalCapBytes       = cfg.RAMCapMB * 1024 * 1024
GoSoftMemLimit      = TotalCapBytes * 0.85            // Passed to debug.SetMemoryLimit()
FixedOverheadEst    = 32 MB (Desktop) | 16 MB (Android)
MountLRUMaxBudget   = 64 MB (Desktop) |  0 MB (Android)  // Dynamic; 0 MB when idle!
TransferChunkBudget = TotalCapBytes - FixedOverheadEst - MountLRUActive - 16 MB (Headroom)
MaxActiveChunkSlots = clamp(TransferChunkBudget / 524288, min=16, max=384)
```

| Metric | Desktop Default (256 MB) | Android Default (64 MB) |
| :--- | :--- | :--- |
| `GOMEMLIMIT` | ~217 MB | ~54 MB |
| Fixed Chunk Buffer Size | 512 KB (`524,288` B) | 512 KB (`524,288` B) |
| Global `sync.Pool` Semaphore | ~160–220 slots (80–110 MB max) | ~40–48 slots (20–24 MB max) |
| Upload/Download Lookahead Ring | **`n` to `n+32`** (16 MB in-flight) | **`n` to `n+12`** (6 MB in-flight) |
| VLC / Video Seek Forward Prefetch | **16 chunks** (8 MB) | **12 chunks** (6 MB) |
| Temp Files Written to SSD/Flash | **0 bytes** | **0 bytes** |

```go
type ChunkBuffer struct {
    Index int
    Data  []byte // Always cap == 524288; len <= 524288
    EOF   bool
}

type BufferPool struct {
    sem  chan struct{} // Bounded capacity == MaxActiveChunkSlots
    pool sync.Pool
}

// Acquire blocks cleanly under backpressure if RAM budget is full.
func (bp *BufferPool) Acquire(ctx context.Context) (*ChunkBuffer, error)
// Release zeros sensitive Vault data if needed, resets len, returns to pool & releases semaphore.
func (bp *BufferPool) Release(buf *ChunkBuffer, wipe bool)
```

## 5.2 Three Unified Zero-SSD Upload Intakes (Desktop, Browser, Android Fix)
Browser security sandboxes and Android Scoped Storage NEVER expose raw filesystem paths. AeroDrive unifies all three platforms behind one Go `UploadSource` interface so the core pipeline stays 100% platform-agnostic and zero-temp-file:

```go
type UploadItem struct {
    RelPath        string
    SizeBytes      int64         // -1 if unknown
    MimeType       string
    ClientThumbB64 string        // Optional 8-15KB WebP captured by UI (<video>/pdf.js)
    OpenReader     func() (io.ReadCloser, error)
}
```

1. **Intake 1 — Desktop Native (`POST /api/v1/transfers/upload-paths`):**
   - Wails native file/folder dialog returns real OS paths.
   - `OpenReader` calls `os.Open(path)` directly -> streams sequentially into RAM ring-buffer.
2. **Intake 2 — Browser Mode (`POST /api/v1/transfers/upload-stream`):**
   - Browser reads `File` / `webkitdirectory` folder entries via `file.stream()` and streams directly in an HTTP request body (chunked transfer encoding, `duplex: 'half'`).
   - Go HTTP handler reads `r.Body` directly into an `io.Pipe()` connected to the RAM ring-buffer -> **NEVER calls `r.ParseMultipartForm()` (which writes `/tmp` files!)** -> strictly uses `multipart.NewReader(r.Body, boundary)` streaming part-by-part directly into RAM!
3. **Intake 3 — Android SAF (`POST /api/v1/transfers/upload-stream` via Kotlin `SAFBridge`):**
   - Android picks files/folders via `ACTION_OPEN_DOCUMENT` / `ACTION_OPEN_DOCUMENT_TREE` (`content://` URIs).
   - Kotlin `SAFBridge` opens `contentResolver.openInputStream(uri)` and streams raw bytes directly over loopback HTTP (`127.0.0.1:<port>`) into Go's `io.Pipe` -> **0 bytes copied to Android internal cache!**

## 5.3 Upload Producer-Consumer Pipeline (`n..n+32` Lookahead)
```text
[UploadItem.OpenReader()]
   |
   +--> (If individual file): TeeReader -> BLAKE3 Hasher (2-4 GB/s) + Pure-Go Image Thumbnailer (if image)
   |      -> If BLAKE3 exists in active DB `blobs`: ABORT upload, ref_count++, instant 0-byte link!
   |
   +--> (If folder or >20 files): Live Stream ZIP Writer (`io.Pipe`, <= 1.9GB rolling volumes)
   |
   v
[512 KB Slicer] -> Acquire(ctx) from BufferPool (blocks cleanly if RAM cap reached)
   |
   v
[Optional Vault Encryptor] -> Wraps stream in 64 KB AES-256-GCM blocks (if Drive == Vault)
   |
   v
[Bounded Lookahead Channel (cap = 32 Desktop / 12 Android)]
   |
   v
[MTProto Upload Workers (upload.saveBigFilePart, file_total_parts = -1)]
   |--> Immediately on ACK: BufferPool.Release(buf, wipe=(drive=="vault")) -> Instant RAM Purge!
   |
   v (On EOF or 1.9 GB Volume Boundary)
[Global 3.2s sendMedia FIFO Queue] -> Telegram Message Committed -> SQLite Blob + Node Transaction
```

## 5.4 Download Pipeline & Interrupted Download Resume (Zero Temp Files!)
```text
[Download Request (NodeID -> DestPath)]
   |
   v
[1. Check `local_transfer_jobs` for existing interrupted job matching (node_id, dest_path)]
   |  - If found & DestPath exists with size >= flushed_bytes:
   |      ResumeStartOffset = (flushed_bytes / 524288) * 524288  (aligned to 512 KB!)
   |      Open DestPath with O_WRONLY, Seek(ResumeStartOffset, io.SeekStart)
   |  - Else:
   |      ResumeStartOffset = 0
   |      Create DestPath cleanly (`os.O_CREATE|os.O_WRONLY|os.O_TRUNC`)
   |
   v
[2. Parallel Fetch Dispatcher (n .. n+24 Desktop / n .. n+12 Android)]
   |  - Resolves virtual byte range -> (blob, telegram_offset) across split parts / ZIP offset / Vault blocks
   |  - Dispatches 512 KB chunk requests across ALL healthy bots (via Per-Worker RefCache)
   |
   v
[3. Ordered Reassembly Ring Buffer (map[chunkIdx]*ChunkBuffer + nextExpectedIdx)]
   |  - Decrypts 64 KB AES-GCM blocks in RAM (if Vault)
   |  - Inflates in RAM via flate.NewReader (if inner ZIP DEFLATE file)
   |  - Whenever `ring[nextExpectedIdx]` is ready:
   |      Sequential write directly to DestPath
   |      Immediately `BufferPool.Release(buf, wipe)` -> RAM flat!
   |      Every 4 MB flushed (8 chunks): update `local_transfer_jobs.flushed_bytes` in SQLite WAL!
   |
   v
[4. On Completion] -> `file.Sync()`, close DestPath, mark job `completed`!
```
- **Why Resume Has Zero Temp Files & Zero Waste:** If a 10 GB video drops internet at 6.42 GB, `local_transfer_jobs.flushed_bytes` recorded `6,421,479,424`. On reconnect, AeroDrive verifies the partial destination file length, seeks directly to that exact aligned offset, and resumes downloading chunk #12,542 — **zero `.part` copy, zero SSD rewrite, 6.42 GB saved!**
- *(Note on `DEFLATE` inner ZIP files: DEFLATE streams are sequential, so small text/code inner files always restart from offset 0 — negligible since compressed text files are tiny; all media `STORE` files, split files, and Vault files resume from exact byte offsets!)*

---

# VI. LIVE-STREAMED SEEKABLE `.zip` PACKAGING, `> 20` AUTO-ZIP RULE & 1.9 GB VOLUME SPLITTING

## 6.1 Upload Packaging Decision Matrix (Enforced in BOTH UI & Go Backend)
| User Selection | Effective Mode | UI Behavior | BLAKE3 Dedup? |
| :--- | :--- | :--- | :--- |
| **1 Single File (`<= 1.9 GB`)** | Individual File | Direct upload | **YES** (`ref_count`) |
| **1 Single File (`> 1.9 GB`)** | Individual Auto-Split (`split_parts`) | Direct streaming split at 1.9 GB | **YES** (whole-file BLAKE3) |
| **2 to 20 Files** | User Choice | Prompt modal: *"Upload Individually"* vs *"Bundle as `.zip` Virtual Folder"* | YES if Individual; **NO** if `.zip` |
| **> 20 Files (21+)** | **Forced Auto-ZIP** | Clear notice banner: *"20+ files detected — automatically bundling into a seekable `.zip` virtual folder for fast, rate-limit-safe upload."* (Editable folder name) | **NO** |
| **Any Folder** | **Always Live `.zip`** | Streams directly into 1 or more standalone `<= 1.9 GB` `.zip` volumes | **NO** |

## 6.2 Hybrid Compression Map Inside `.zip` (`core/archive/compression.go`)
- **`STORE` (Method `0`, Zero Compression, Instant O(1) Byte-Range Seek & VLC Playback):**
  - Video: `.mp4`, `.mkv`, `.webm`, `.mov`, `.avi`, `.m4v`, `.ts`, `.flv`
  - Image: `.jpg`, `.jpeg`, `.png`, `.webp`, `.heic`, `.heif`, `.avif`, `.gif`
  - Audio: `.mp3`, `.aac`, `.m4a`, `.opus`, `.ogg`, `.flac`
  - Docs/Packages: `.pdf`, `.docx`, `.xlsx`, `.pptx`, `.zip`, `.7z`, `.rar`, `.gz`, `.zst`, `.xz`, `.apk`, `.deb`, `.rpm`, `.dmg`, `.iso`
- **`DEFLATE` (Method `8`, Level 3 Fast, Low-CPU RAM Compression):**
  - Text/Code/Data: `.txt`, `.md`, `.json`, `.csv`, `.xml`, `.yaml`, `.yml`, `.html`, `.css`, `.js`, `.ts`, `.tsx`, `.go`, `.py`, `.rs`, `.c`, `.cpp`, `.java`, `.kt`, `.sql`, `.log`, `.svg`, `.bmp`, `.wav`, `.srt`, `.vtt`
  - Single-file extraction fetches ONLY `[inner_offset, inner_offset + inner_comp_size)` and pipes through `compress/flate.NewReader` in RAM.

## 6.3 Exact Live-Streaming 1.9 GB `.zip` Volume Splitter (`core/archive/stream_zip.go`)
1. `MAX_ZIP_VOLUME_PAYLOAD = 1,950,000,000` bytes (~1.816 GiB). Leaves ~42 MiB safety headroom for ZIP64 Central Directory + EOCD + ADVC encryption headers, strictly below Telegram's `1,992,294,400` B (3,800-part) cap.
2. **Exact Offset Recording (`countingWriter`):**
   - Standard Go `archive/zip.Writer` writes a Local File Header (30 bytes + `len(name)` + extra) BEFORE file data, with General Purpose Bit Flag `0x08` (Data Descriptor written *after* payload so streaming needs zero seeking!).
   - Our `offsetTrackingWriter` records `dataStartOffset = cw.BytesWritten()` at the exact byte immediately after `zipWriter.CreateHeader(hdr)` returns!
   - After `io.Copy(entryWriter, src)` finishes, we record `compSize = cw.BytesWritten() - dataStartOffset` (before closing the entry / writing Data Descriptor).
   - **Verification Invariant:** Reading `[dataStartOffset, dataStartOffset + compSize)` directly from Telegram gives the EXACT raw bytes (for `STORE`) or raw RFC 1951 deflate stream (for `DEFLATE`) — zero ZIP header parsing needed at download/stream time!
3. **Dynamic Rolling Across Volumes (Zero Wait, Zero SSD):**
   - Before adding file `F` of size `S`:
     - **If `S > MAX_ZIP_VOLUME_PAYLOAD` (e.g., a 6 GB movie inside a folder):** Skip packing `F` into the `.zip`; queue `F` seamlessly as a 1.9 GB auto-split file (`split_parts`) under the exact same VFS `parent_id` folder!
     - **If `cw.BytesWritten() + S > MAX_ZIP_VOLUME_PAYLOAD` (and current volume has >= 1 file):**
       1. Call `zipWriter.Close()` -> writes Central Directory (~50 KB) + EOCD into `pipeW`, closes `pipeW`.
       2. Volume 1 (`Folder_vol1.zip`) finishes streaming its final 512 KB chunk and commits via `sendMedia`.
       3. Immediately instantiate a new `io.Pipe()` + `zip.NewWriter()` for `Folder_vol2.zip` and continue streaming at `t + 1 ms`!
   - **Standalone Validity Guarantee:** Every `Folder_volN.zip` in `#Normal-Drive` passes standard `unzip -t` / WinRAR / 7-Zip extraction independently, while AeroDrive VFS merges all volumes under ONE unified `zip_virtual_folder` node!

---

# VII. ZERO-KNOWLEDGE ENCRYPTED VAULT: KEY HIERARCHY, `.vault` BINARY FORMAT & RAM `:memory:` DB

## 7.1 Dual VFS Isolation Architecture (Zero Metadata Leakage)
This is AeroDrive's strongest privacy guarantee:
- **`normal_vfs.db`:** Standard local SQLite WAL file on disk (`<data_dir>/normal_vfs.db`). Opens immediately at launch without any password. Syncs compressed snapshots/deltas to `#VFS-Index-Backups` as `normal_snap_<rev>.db.zst` / `normal_delta_<rev>.json.zst`.
- **`vault_vfs.db`:** NEVER exists as a plaintext SQLite file on SSD, HDD, flash storage, or Telegram!
  - **At Rest (Disk & Telegram):** Exists ONLY as `<data_dir>/vault_vfs.vdb` (and `vault_snap_<rev>.vdb` / `vault_delta_<rev>.vdelta` on `#VFS-Index-Backups`), encrypted with AES-256-GCM using a dedicated HKDF subkey derived from the Vault Master Key (`info="aerodrive-vault-vfs-v2"`).
  - **While Unlocked:** Go decrypts & Zstd-decompresses `vault_vfs.vdb` into an in-memory byte slice and loads it via SQLite deserialize into **`file::memory:?cache=private`** inside Go's RAM! Even 10,000 Vault files occupy only ~3–5 MB in RAM.
  - **On Mutation:** Local writes hit the `:memory:` DB instantaneously (< 1 ms) and schedule a debounced flush -> `VACUUM INTO` / serialize -> Zstd compress -> AES-256-GCM encrypt -> atomic write to `vault_vfs.vdb` (disk) + debounced sync to `#VFS-Index-Backups`.
  - **On Lock / Auto-Lock / Tab-Switch / Shutdown:** Final encrypted flush -> `vaultDB.Close()` (immediately frees `:memory:` SQLite pages) -> `memzero` 256-bit Master Key -> revoke all Vault VLC stream tokens -> clear Vault thumbnail RAM cache!

## 7.2 Master Key Hierarchy & Recovery (`core/vault/keystore.go`)
```text
                    +-------------------------------------------+
                    |   Random 256-bit Master Key (MK)          |
                    |   Generated via crypto/rand (32 bytes)    |
                    |   RAM-ONLY ([32]byte) -> memzero on Lock  |
                    +---------------------+---------------------+
                                          |
          +-------------------------------+-------------------------------+
          |                               |                               |
          v                               v                               v
+-------------------+           +-------------------+           +------------------------+
| Slot 1: Password  |           | Slot 2: Recovery  |           | Slot 3: Android Bio    |
| (Argon2id)        |           | (24-Word BIP-39)  |           | (Optional, Local Only) |
| - >= 10 chars     |           | - 256-bit entropy |           | - BIOMETRIC_STRONG     |
| - >=1 U/L/Dig/Sym |           | - Standard English|           | - Hardware KeyStore    |
| - t=3, m=64MB,p=4 |           |   BIP-39 wordlist |           | - Invalidated on new   |
| - 32B random salt |           | - HKDF-SHA256 key |           |   fingerprint added    |
| - AES-256-GCM(MK) |           | - AES-256-GCM(MK) |           | - Button: "Password"   |
+-------------------+           +-------------------+           +------------------------+
```
- **Vault Header (`vault.hdr.json` — stored locally & pinned in `#VFS-Index-Backups`):** Contains ONLY public KDF parameters (`argon2_salt`, `t`, `m`, `p`), `slot1_wrapped_mk_b64`, `slot2_wrapped_mk_b64`, and a `key_check_tag` (AES-GCM encrypted constant `"AERODRIVE-MK-OK"` to verify unlock cleanly).
- **Password Policy Validator (Go + React):**
  - `len(runes) >= 10`
  - Contains `>= 1` uppercase (`unicode.IsUpper`), `>= 1` lowercase (`unicode.IsLower`), `>= 1` digit (`unicode.IsDigit`), `>= 1` symbol (`unicode.IsPunct || unicode.IsSymbol`).
- **Password Change Without Re-Encrypting Files:** Unlock MK using current password OR 24-word phrase -> generate new 32-byte salt -> derive new Argon2id key -> re-wrap existing MK into `slot1_wrapped_mk_b64` -> push updated `vault.hdr.json`. Zero Vault files touched!

## 7.3 Single-File `.vault` Binary Format (ADVC v2 — 64 KB Seekable Blocks)
Every Vault file or Vault `.zip` volume uploads to `#Encrypted-Vault` as **ONE single opaque file** (`v_<uuidv7>.vault`, <= 1.9 GB) — zero Telegram clutter, zero leaked filenames!

```text
+================================================================================+
|                         ADVC v2 FILE HEADER (64 Bytes)                         |
+--------+--------+--------------------------------------------------------------+
| Offset | Length | Field                                                        |
+--------+--------+--------------------------------------------------------------+
| 0..3   | 4 B    | Magic: "ADVC" (0x41 0x44 0x56 0x43)                          |
| 4      | 1 B    | Version: 0x02                                                |
| 5      | 1 B    | Flags: bit0=is_zip_volume, bit1=is_split_part                |
| 6..7   | 2 B    | Block Size Exponent (uint16 LE): 16 -> 2^16 = 65,536 B (64KB)|
| 8..39  | 32 B   | Random File Salt (crypto/rand)                               |
| 40..51 | 12 B   | Base Nonce Prefix: 8 random bytes || 4 zero bytes            |
| 52..59 | 8 B    | Original Plaintext Total Size (uint64 LE; 0 if streamed ZIP) |
| 60..63 | 4 B    | Header CRC32 (IEEE over bytes 0..59)                         |
+--------+--------+--------------------------------------------------------------+
|                     ENCRYPTED BLOCK i (i = 0, 1, ..., N)                       |
+--------------------------------------------------------------------------------+
| Subkey = HKDF-SHA256(ikm=MK, salt=FileSalt, info="aerodrive-advc-v2-block")    |
| Nonce  = BaseNoncePrefix[0..7] || uint32_be(i)   (Max 2^32 blocks = 256 TB!)   |
| AAD    = "ADVC" || 0x02 || FileSalt || uint64_be(i) || uint8(isFinalBlock)     |
| Record = AES-256-GCM-Seal(Subkey, Nonce, PlaintextBlock_i, AAD)                |
| Size   = len(PlaintextBlock_i) + 16 bytes GCM Tag (65,552 B for full block)    |
+================================================================================+
```

### Exact O(1) Random-Access Seek Formula (For VLC & Single-File `.zip` Extraction)
Given desired plaintext byte range `[P_start, P_end)` inside a `.vault` file:
- `block_start = P_start / 65536`
- `block_end   = (P_end - 1) / 65536`
- `cipher_start = 64 + block_start * 65552`
- `cipher_end   = 64 + (block_end + 1) * 65552`
- Align `[cipher_start, cipher_end)` outward to **512 KB (`524288` B)** Telegram chunk boundaries, fetch in parallel via Bot Pool, authenticate & decrypt ONLY blocks `block_start..block_end` in RAM, slice exact `[P_start % 65536 ...]` plaintext bytes, and `memzero` temporary plaintext buffers immediately!
- **Security Proofs:**
  - Reordering blocks -> AAD `block_index` mismatch -> GCM auth failure.
  - Truncating end of file -> Final block lacks `isFinalBlock=1` AAD -> GCM auth failure.
  - Swapping blocks between two files -> AAD `FileSalt` mismatch -> GCM auth failure.
  - Storage overhead -> `16 / 65536 = 0.0244%` (~470 KB on a 1.9 GB movie).

## 7.4 Vault Auto-Lock & RAM Zeroization
- **Configurable Triggers:**
  - Inactivity timeout: `60s`, **`120s` (2 min default)**, `300s` (5 min), `900s` (15 min), or Custom seconds.
  - **Tab Switch / Window Blur / App Background:** Enabled by default (`vault_lock_on_tab_switch = true`); frontend listens to `document.visibilitychange` and Android `onStop` to fire `POST /api/v1/vault/lock` immediately (or optional 10s grace).
  - **OS Screen Lock / Sleep:** Desktop OS power events lock Vault immediately.
  - **Manual Lock Button:** Persistent lock icon in header bar whenever Vault is open.

---

# VIII. ZERO-BLOAT CLIENT-ASSISTED THUMBNAIL ENGINE & `.atp`/`.vatp` CLOUD PACKS

## 8.1 Zero-Bloat Generation Matrix (No 80 MB Bundled `ffmpeg`!)
| Media Type | Upload Source | Thumbnail Engine | Target Size | Temp SSD Files |
| :--- | :--- | :--- | :--- | :--- |
| **Images (`.jpg`, `.png`, `.webp`, `.gif`, `.bmp`)** | All (App UI, Browser, PC-Sync, Android) | **100% Pure Go in RAM** (`image` + Lanczos resize to max 320px + WebP quality 70) | **8–15 KB** | **0** |
| **Videos (`.mp4`, `.webm`, `.mov`, `.mkv`)** | **App UI (Desktop / Browser / Android)** | **Client-Assisted Hardware `<video>` + `<canvas>`:** Frontend seeks to `min(2.0s, duration*0.1)`, draws 320px frame on offscreen `<canvas>`, exports `image/webp` (~50 ms), sends inline with upload request! | **10–15 KB** | **0** |
| **PDFs (`.pdf`)** | **App UI (Desktop / Browser / Android)** | **Client-Assisted `pdf.js` `<canvas>`:** Renders Page 1 at 320px width into WebP (~60 ms), sends inline with upload! | **8–12 KB** | **0** |
| **Videos / PDFs** | **Background PC-Sync (`fsnotify`)** | Auto-detects optional system `ffmpeg` in `$PATH` (`ffmpeg -i pipe:0 -vframes 1 -f image2pipe pipe:1`, zero temp files). If `ffmpeg` absent -> displays crisp File-Type badge; on user's **first preview/open**, frontend lazily captures 320px WebP and posts to `POST /api/v1/thumbs/:drive/:node_id`! | **8–15 KB** | **0** |

## 8.2 Cloud Thumbnail Pack Format (`.atp` & `.vatp`)
Batching 50–100 thumbnails into ~1 MB packs prevents Telegram message flooding and makes full-library cache rebuilds nearly instantaneous:

```text
+=======================================================================+
| AeroDrive Thumbnail Pack (.atp Normal / .vatp Vault Encrypted)        |
+=======================================================================+
| [0..3]   Magic: "ATP2"                                                |
| [4..7]   EntryCount (uint32 LE, e.g. 80)                              |
| [8..]    Index Table: EntryCount * 24 Bytes                           |
|            - NodeID_UUID (16 bytes raw UUIDv7)                        |
|            - Offset      (uint32 LE relative to start of payload)     |
|            - Size        (uint32 LE WebP byte length)                 |
| [Payload] Concatenated raw WebP blobs [WebP_0][WebP_1]...[WebP_K]     |
+=======================================================================+
```
- **Pack Flush Policy:** Pending RAM thumbnail queue flushes into a new pack uploaded to `#Thumbnails` whenever:
  - Queue reaches **80 thumbnails** OR **1.0 MB**, OR
  - **15 seconds** pass after last upload finishes.
- **Vault Thumbnail Packs (`.vatp`):** The entire `.atp` byte buffer is wrapped in ADVC v2 (AES-256-GCM with Vault Master Key) before upload to `#Thumbnails` as `vt_<uuid>.vatp`.
- **Cache Wipe / Brand-New Device Recovery:**
  - Local cache holds decoded thumbnails in a bounded LRU (`100 MB` Desktop / `30 MB` Android).
  - If local cache is wiped or user logs into a new device, scrolling the gallery coalesces visible `thumb_pack_msg_id`s -> fetches 1–2 MB packs in parallel via Bot Pool -> **10,000 thumbnails restore in ~2–5 seconds** without ever downloading a single original video or photo!

---

# IX. DUAL SQLITE VFS ARCHITECTURE, FAST `VACUUM`+ZSTD COMPRESSION, INDIVIDUAL BLAKE3 DEDUP & 30-DAY TRASH

## 9.1 Fast Maximum DB Compression (`VACUUM` + Pure-Go Zstd)
To keep both local encrypted Vault storage and Telegram `#VFS-Index-Backups` tiny and lightning fast:
- **Library:** `github.com/klauspost/compress/zstd` (100% Pure Go, SIMD-accelerated assembly on amd64/arm64, zero CGO).
- **Compression Level:** `zstd.SpeedDefault` (Level ~3) — achieves **70%–80% compression ratio** on SQLite files (e.g., 10 MB SQLite DB -> **~1.8–2.5 MB**) at > 300 MB/s (~40–80 ms total)!
- **Snapshot Pre-Compaction (`VACUUM`):**
  - Before generating a cloud snapshot of `normal_vfs.db`, AeroDrive uses SQLite's online backup API into an in-memory buffer -> executes `VACUUM;` in RAM (eliminating 100% of dead B-tree freelist pages) -> pipes directly into `zstd.Encoder`!
  - For `vault_vfs.db`, it is already in RAM `:memory:` -> `VACUUM;` -> serialize bytes -> `zstd.Encoder` -> AES-256-GCM encrypt -> atomic save `.vdb` & upload!

## 9.2 Strict Individual-File-Only BLAKE3 Deduplication
- **Rule:** BLAKE3 deduplication is enabled **STRICTLY for individual file uploads** (`blobs.kind = 'single'`).
- **Zero Folder/ZIP Deduplication:** Folder `.zip` uploads (`blobs.kind = 'zip_volume'`) NEVER compute or index cross-ZIP dedup hashes (not even as an optional toggle) — keeping RAM/CPU ultra-light and every Telegram `.zip` 100% self-contained.
- **Database Isolation:** Because `normal_vfs.db` and `vault_vfs.db` are completely separate SQLite databases, Normal Drive and Encrypted Vault deduplication namespaces are physically impossible to cross-link.
- **Exact Dedup Transaction:**
  1. Compute 256-bit `blake3.Sum256` while streaming file (`2–4 GB/s` in Pure Go `zeebo/blake3` with AVX2/NEON).
  2. Query `SELECT id, total_bytes FROM blobs WHERE kind = 'single' AND blake3_hash = ?`.
  3. **Hit:**
     ```sql
     BEGIN IMMEDIATE;
     UPDATE blobs SET ref_count = ref_count + 1 WHERE id = ?;
     INSERT INTO nodes (...) VALUES (..., blob_id = ?, ...);
     INSERT INTO delta_log (op, entity_id, payload_json, created_at) VALUES (...);
     COMMIT;
     ```
     -> **0 MB uploaded, instant completion, `dedup_saved_bytes += total_bytes`!**
  4. **Miss:** Stream upload to Telegram -> insert `blobs` (`ref_count = 1`) + `nodes` + `delta_log`.

## 9.3 30-Day Trash & Safe `ref_count` Lifecycle
| Operation | `nodes.is_trashed` | `blobs.ref_count` | `blobs.dead_bytes` | Telegram Server Call |
| :--- | :--- | :--- | :--- | :--- |
| **Move to Trash (Soft Delete)** | `0 -> 1`, `trashed_at = now` | **UNCHANGED** (stays >= 1) | Unchanged | **NONE** (30-day safety net!) |
| **Restore from Trash** | `1 -> 0`, `trashed_at = NULL` | Unchanged | Unchanged | **NONE** (instant restore) |
| **Permanent Delete (Individual, `ref_count > 1`)** | Node row deleted | `ref_count = ref_count - 1` (still >= 1) | Unchanged | **NONE** — other folder's copy remains 100% intact! |
| **Permanent Delete (Individual, `ref_count == 1`)** | Node row deleted | `1 -> 0`, blob row deleted | N/A | `channels.deleteMessages(channel_id, [message_id])` |
| **Permanent Delete (Split File, `ref_count == 1`)** | Node + `split_parts` deleted | All part blobs `1 -> 0` | N/A | Batch `channels.deleteMessages(channel_id, [part_msg_ids...])` |
| **Permanent Delete (Inner `.zip` File, live siblings remain)** | Node row deleted | Unchanged | `dead_bytes += inner_comp_size` | None (emits `storage.repack_alert` if `dead_bytes/total_bytes >= repack_threshold_pct`) |
| **Permanent Delete (Last surviving file in `.zip`)** | Node row deleted | `1 -> 0`, blob row deleted | N/A | `channels.deleteMessages(channel_id, [zip_message_id])` |
| **Trash Auto-Reaper (Startup + Every 6 Hours)** | Finds `is_trashed = 1 AND trashed_at < now - 2592000` | Executes Permanent Delete above | Executes flow above | Purges expired blobs automatically |


---

# X. CRASH-PROOF DEBOUNCED DELTA + SNAPSHOT CLOUD SYNC & MULTI-DEVICE CONFLICT DIFF ENGINE

## 10.1 Why Dual-Stream Debounced Sync Is Mandatory
Both `normal_vfs.db` and `vault_vfs.db` sync independently to `#VFS-Index-Backups` using distinct filename prefixes (`normal_*` vs `vault_*`):
- Uploading a full DB after every single file in a 200-file upload would trigger immediate `FLOOD_WAIT` and overwrite concurrent changes from another device.
- Instead, AeroDrive combines **Instant Local Commit** + **Debounced Delta Logs** + **Compacted Snapshots**.

## 10.2 Exact Sync State Machine (`core/syncer/engine.go`)
```text
[Any Local Mutation: Upload / Rename / Move / Trash / Repack / ResumePos]
   |
   +--> (Normal Drive): Commit to `normal_vfs.db` WAL (< 2 ms) + append `delta_log` row + `local_rev++`
   +--> (Vault Drive):  Commit to `:memory:` `vault_vfs.db` (< 1 ms) + append `delta_log` row + `local_rev++`
                        + schedule 2s atomic flush to local encrypted `vault_vfs.vdb`
   |
   +--> Start/Reset `IdleDebounceTimer` (default 10 seconds)
   +--> Start `MaxWaitCheckpointTimer` (default 30 seconds, if not running)
   |
   v (When EITHER 10s idle OR 30s checkpoint fires — OR user clicks manual "Push Sync")
[Bundle all rows where `delta_log.synced_msg_id IS NULL`]
   |
   +--> Serialize JSON array -> Pure-Go Zstd compress (~1–5 KB)
   +--> (If Vault): Encrypt compressed bytes with ADVC v2 (`vault_delta_<rev>.vdelta`)
   +--> (If Normal): Upload directly (`normal_delta_<rev>.json.zst`)
   +--> Push via Global 3.2s `sendMedia` Queue to `#VFS-Index-Backups`
   +--> Mark `synced_msg_id = msg.ID` and `meta.base_rev = local_rev`
   |
   v (Trigger Compaction if `deltas_since_last_snapshot >= 20` OR on Graceful App Close / Vault Lock)
[Create Compacted Snapshot]
   |
   +--> In-memory copy + `VACUUM;` + Pure-Go Zstd compress (70-80% smaller!)
   +--> (If Vault): AES-256-GCM encrypt -> `vault_snap_<rev>.vdb`
   +--> (If Normal): `normal_snap_<rev>.db.zst`
   +--> Upload to `#VFS-Index-Backups`
   +--> Auto-purge all superseded delta messages (`rev <= snap_rev`)
   +--> Auto-purge old snapshots, ALWAYS retaining the **latest 3 safety snapshots**!
```

## 10.3 Startup Reconciliation & Multi-Device Conflict Resolution Algorithm
Runs automatically on startup (for Normal Drive) and immediately upon Vault Unlock (for Vault Drive), plus manually via the toolbar **Pull / Push Sync** button:

1. Fetch message headers from `#VFS-Index-Backups` (paginated newest-first until the latest snapshot for that drive is found, plus all deltas newer than that snapshot).
2. Extract `remote_rev` (latest message's revision) and compare against local `local_rev` and `base_rev`:

| Condition | Meaning | Automatic Action |
| :--- | :--- | :--- |
| `local_rev == remote_rev` | Fully synced | None (`state = "idle"`). |
| `local_rev == base_rev && remote_rev > base_rev` | Another device made newer edits | **Silent Fast-Forward:** If `<= 50` deltas ahead, replay remote deltas cleanly into local DB; if `> 50` deltas or fresh device, download & load latest snapshot + trailing deltas! |
| `remote_rev == base_rev && local_rev > base_rev` | Local device edited offline or crashed before pushing | **Silent Auto-Push:** Push unsynced local deltas to Telegram immediately. |
| `local_rev > base_rev && remote_rev > base_rev` | **Divergence** (PC & Android both edited while offline, or rare crash divergence) | Run **3-Way Node-Level Merge** (below). |

### 3-Way Node-Level Merge Algorithm
- Collect `LocalOps` (unsynced local `delta_log` entries) and `RemoteOps` (remote deltas since `base_rev`).
- Partition by `entity_id` (`node_id`):
  1. **Disjoint Nodes (99% of cases — e.g., PC added `Report.pdf` while Android added `Photo.jpg`):**
     - Apply all non-conflicting `RemoteOps` directly to local DB, retain all `LocalOps`, bump `local_rev = max(local, remote) + 1`, and push combined merge delta automatically. **Zero user interruption, zero data loss!**
  2. **True Same-Node Collision (Exact same `node_id` renamed/moved/modified differently on both devices):**
     - Emit WebSocket event `vfs.sync_state = "conflict"` and open the **Conflict Diff Modal** showing side-by-side metadata (path, name, size, timestamp, device):
       - **Keep Local:** Overwrites cloud node with local state.
       - **Keep Cloud:** Replaces local node with cloud state.
       - **Keep Both:** Keeps cloud node intact and inserts local copy as `<stem> (Conflict YYYY-MM-DD HH-MM)<ext>` with a new UUIDv7.

---

# XI. VIRTUAL OVERLAY EDITS & ZERO-SSD-WEAR DEAD-BYTE ARCHIVE REPACKING

Because Telegram messages (including `.zip` volumes) are immutable once committed:

## 11.1 Zero-Bandwidth Virtual Overlay Operations
- **Rename File / Folder Inside `.zip`:** Updates `nodes.name` in SQLite (< 1 ms, 0 bytes transferred).
- **Move File Out of / Into `.zip` Virtual Folder:** Updates `nodes.parent_id` in SQLite (< 1 ms, 0 bytes transferred).
- **Add New File Into Existing `.zip` Virtual Folder:** Uploads the new file (or small delta `.zip` if `> 20` files) and links its `nodes.parent_id` to the existing virtual folder — seamlessly displayed together in UI.
- **Delete File Inside `.zip`:** Moves to 30-day Trash (`is_trashed = 1`). On permanent delete, removes node row and runs `UPDATE blobs SET dead_bytes = dead_bytes + ? WHERE id = ?`.

## 11.2 User-Configurable Dead-Byte Repack Engine (`core/archive/repack.go`)
- **Setting:** `repack_threshold_pct` (default **`30%`**, user-configurable **`5%` to `90%`** in Settings).
- **Alert Trigger:** Whenever `(blob.dead_bytes * 100) / blob.total_bytes >= repack_threshold_pct`, Go emits `storage.repack_alert` -> UI displays a subtle reclaim badge + **"Repack / Reclaim Space"** action (also available manually on any `.zip` virtual folder at any time!).
- **Zero-SSD-Wear Live Repack Pipeline:**
  1. Query all surviving non-trashed `nodes` referencing `old_blob_id`, sorted by `inner_offset ASC`.
  2. Open a fresh live streaming `.zip` upload pipeline (`io.Pipe` -> 512 KB `sync.Pool` -> optional Vault ADVC v2 -> MTProto workers).
  3. For each surviving node:
     - Fetch ONLY `[inner_offset, inner_offset + inner_comp_size)` from `old_blob_id` in RAM.
     - For `STORE` files, write raw bytes directly into new `.zip` `STORE` entry; for `DEFLATE` files, write raw compressed stream (`zipWriter.CreateRaw` — zero recompression CPU!).
     - Record new `new_inner_offset`.
  4. Commit `new_blob_id` to Telegram.
  5. Inside one atomic SQLite transaction:
     - Point all surviving nodes to `new_blob_id` + updated `inner_offset`s.
     - Delete `old_blob_id` row.
  6. Call `channels.deleteMessages(channel_id, [old_message_id])` to reclaim Telegram space cleanly!

---

# XII. LOCAL-ONLY BOT TOKEN & CONFIG PORTABILITY (QR CODE & ENCRYPTED `.aeroconfig`)

## 12.1 Strict Zero-Cloud-Sync Policy for Bot Tokens
- Bot tokens (`123456:ABC-DEF...`) are stored **EXCLUSIVELY in each device's OS-native encrypted credential store** (`core/config/credstore.go`).
- Bot tokens are **NEVER uploaded to Telegram** (eliminates key-bootstrap chicken-and-egg problems, eliminates multi-bot blast radius if Telegram account is ever compromised, and works identically for users with or without a Vault).
- MTProto session `auth_key` files are **NEVER exported or synced** — each device (PC, Laptop, Android) generates its own unique MTProto `auth_key` from the raw bot token so Telegram never throws `AUTH_KEY_DUPLICATED` when PC and Android run simultaneously!

## 12.2 Cross-Device Transfer: Local QR Code & Password-Protected `.aeroconfig`
To move 5–10 bot tokens + settings (+ optional `api_id`/`api_hash`) from PC to Android in 2 seconds:

### Encrypted Payload Format (`.aeroconfig` / QR Payload)
```text
Plaintext JSON:
{
  "version": 2,
  "created_at": 1766150000,
  "api_id": 12345678,             // Optional (checkbox in Export UI)
  "api_hash": "...",              // Optional
  "bot_tokens": ["...", "..."],   // Optional (raw tokens only; NEVER auth_keys)
  "settings": { ... }             // RAM caps, repack %, auto-lock prefs, etc.
}

Envelope Binary (Base64URL encoded for QR or raw file for `.aeroconfig`):
[0..3]   Magic: "ADCF"
[4]      Version: 0x02
[5..20]  16-byte random Argon2id Salt
[21..32] 12-byte random AES-256-GCM Nonce
[33..]   AES-256-GCM(Key=Argon2id(passphrase, salt, t=3, m=32MB, p=2), Nonce, Zstd(PlaintextJSON), AAD="ADCF\x02")
```
- **Local QR Code Mode:**
  - User enters a quick one-time transfer passphrase (e.g., 6–12 chars) on PC -> AeroDrive displays an animated/single crisp QR code (if payload > 1.2 KB, splits into clean numbered QR frames `1/2`, `2/2` cycling every 1.2s).
  - User scans with AeroDrive Android's camera -> enters same transfer passphrase -> Android validates tokens via MTProto, promotes/verifies admin status, and stores them encrypted in Android Hardware KeyStore!
- **Encrypted File Mode:**
  - Saves `aerodrive-backup-YYYY-MM-DD.aeroconfig` locally -> user copies via USB/Nearby Share/Airdrop-alternative -> imports on target device with passphrase.

---

# XIII. HYBRID SMART DESKTOP DRIVE MOUNT (PURE-GO LINUX `go-fuse/v2` & DYNAMIC WINDOWS WINFSP)

*(Strictly Desktop-Only. Excluded from Android builds via `//go:build desktop_mount`.)*

## 13.1 Platform Driver Strategy (Zero Linux CGO!)
| OS | Go Library | Build Tag | System Dependency | Behavior If Driver Missing |
| :--- | :--- | :--- | :--- | :--- |
| **Linux** | **`github.com/hanwen/go-fuse/v2`** (**100% Pure Go**, `CGO_ENABLED=0`) | `//go:build linux && desktop_mount` | Kernel `/dev/fuse` + `fusermount3` (pre-installed on 99% of distros) | Clean UI banner: *"Install `fuse3` package to enable Native Mount"* — app works normally. |
| **Windows** | **`github.com/winfsp/cgofuse`** (Dynamic WinFsp DLL loader) | `//go:build windows && desktop_mount` | Optional **WinFsp** (`winfsp-x64.dll` loaded dynamically at runtime) | App NEVER crashes if WinFsp absent; Settings shows 1-click download link for WinFsp (`WINFSP_NOT_INSTALLED`). |
| **Android** | Stub (`core/mount/stub_android.go`) | `//go:build android` | None | Always returns `501 MOUNT_UNSUPPORTED_PLATFORM`; Mount menu hidden in Android UI. |

## 13.2 Zero-Idle RAM LRU Cache (`core/mount/lru.go`)
- Caches active 512 KB chunks for currently open mounted files up to `min(64 MB, RAMCapMB / 4)`.
- **Strict 0 MB Idle Guarantee:**
  - Tracks `openFileHandles atomic.Int32` and `lastAccessNano atomic.Int64`.
  - Background reaper ticks every 15 seconds: when `openFileHandles == 0` AND `time.Since(lastAccess) >= 60s`, it evicts 100% of cached entries back to `BufferPool` (`memzero`ing any Vault entries) and calls `debug.FreeOSMemory()`. Steady-state idle RAM footprint = **0 MB**.

## 13.3 Complete FUSE/WinFsp Operations Matrix
| OS File Explorer / App Operation | Go Mount Implementation | RAM / SSD Behavior |
| :--- | :--- | :--- |
| `Readdir` / `Lookup` / `Getattr` | Instant query on `normal_vfs.db` WAL (or `:memory:` `vault_vfs.db` if Vault mounted & unlocked) | < 3 ms, 0 network, 0 SSD wear |
| `Open(O_RDONLY)` + `Read(offset, size)` | Served via RAM Ring-Buffer + 16-chunk forward prefetch + LRU cache | 0 SSD wear; VLC plays smoothly! |
| `Create` + Sequential `Write` (Drag-Drop / Copy-Paste new file) | Pipes sequential bytes directly into `core/pipeline` live RAM upload stream! Optional setting `mount_open_drawer_on_drop` pops open App Transfer Drawer or shows silent tray toast. | 0 SSD temp files |
| `Rename` / `Mkdir` / `Unlink` / `Rmdir` | Instant VFS SQLite mutation (`Unlink` moves to 30-day Trash!) | < 2 ms, triggers 10s debounced VFS sync |
| `Open(O_RDWR)` on File **`<= 25 MB`** *(configurable 10–50 MB)* | Downloads current file into a bounded RAM `bytes.Buffer`, applies OS writes in RAM, and on `Flush()/Release()` re-uploads via RAM pipeline & replaces VFS node. **Emits `mount.inplace_warning` EVERY TIME** (unless user explicitly disabled `mount_inplace_warn_enabled` in Settings): *"Re-uploading edited file (uses full file bandwidth). You can disable this warning in Settings."* | Zero SSD temp; protects user bandwidth awareness |
| `Open(O_RDWR)` on File **`> 25 MB`** | Immediately returns `syscall.EROFS` / `EACCES` + desktop notification: *"Files over 25 MB cannot be edited in-place to protect RAM & bandwidth. Copy locally to edit, then drag back."* | Protects 256 MB RAM ceiling 100% |
| **Vault Auto-Locks While Mounted** | Immediately fails all open Vault read/write handles with `EACCES`, flushes/wipes LRU cache (`memzero`), and unmounts Vault virtual mountpoint automatically! | Zero plaintext exposure |

---

# XIV. PC FOLDER AUTO-SYNC (`fsnotify`) & ANDROID SAF AUTO-SYNC

## 14.1 Desktop Folder Watcher (`core/pcsync/watcher.go`)
- Uses `github.com/fsnotify/fsnotify` with recursive subdirectory registration (automatically adds newly created subdirectories to the watcher).
- **Editor Save-Storm Coalescing:** Modern editors (VS Code, LibreOffice, Word) perform `CREATE temp -> WRITE -> RENAME -> CHMOD` bursts. AeroDrive debounces every file path with a **2-second size+mtime stability check** before queuing upload.
- **Ignore Engine:**
  - Built-in ignores: `.DS_Store`, `Thumbs.db`, `desktop.ini`, `*.tmp`, `*.part`, `*.crdownload`, `~$*`, `.git/index.lock`, `.aerodrive-ignore`.
  - Reads optional `.aeroignore` file (`.gitignore`-style globs) inside each synced root folder.
- **Change Detection Table (Local Only):** Tracks `(rule_id, rel_path, size_bytes, mtime_ns, blake3_hash)` locally so restarting AeroDrive scans 10,000 local files in < 200 ms using `(size, mtime)` fast-path and never re-uploads unchanged files.
- **Modes:**
  1. **`upload` (Backup Mode — Default):** Local additions/edits mirror to Telegram; local deletions optionally ignored or moved to AeroDrive 30-day Trash.
  2. **`two_way` (Google Drive Sync):** Remote additions/edits also pull cleanly into the local PC folder using the Zero-SSD sequential download pipeline; same-file conflicts rename safely (`file (Conflict).ext`).

## 14.2 Android Folder Auto-Sync (`SAFBridge` + `WorkManager`)
- User grants persistent access to any folder (e.g., `DCIM/Camera`, `Download`, `Documents`) via `Intent.ACTION_OPEN_DOCUMENT_TREE` + `takePersistableUriPermission`.
- Kotlin `SAFSyncWorker` runs periodically via `WorkManager` (configurable: Wi-Fi only, Charging only, or Instant on `ContentObserver`) and streams new/changed `DocumentFile` URIs via `ContentResolver.openInputStream(uri)` directly into `POST /api/v1/transfers/upload-stream` while `GoEngineService` (`dataSync`) is active — **0 bytes copied to internal cache!**

---

# XV. LOCAL HTTP/WEBSOCKET API, VLC BYTE-RANGE MEDIA STREAMER & ERROR CODE CATALOG

*(Complete route table and DTO shapes live in `memory/CONTRACTS.md`.)*

## 15.1 Zero-Copy VLC & Built-In Media Range Streamer (`core/api/stream.go`)
```go
// TelegramReadSeeker implements io.ReadSeeker over:
// - Single Normal File
// - Multi-part 1.9 GB Split File (virtual offset -> part_index + local_offset)
// - Inner .zip File (STORE mode -> zip_inner_offset + offset)
// - Encrypted .vault File (64 KB AES-GCM block math -> aligned 512 KB fetch -> RAM decrypt)
type TelegramReadSeeker struct {
    node       *vfs.Node
    blobs      []*vfs.Blob
    pos        int64
    totalSize  int64
    prefetcher *pipeline.StreamPrefetcher // 16-chunk (8 MB) forward ring buffer
}
```
- **HTTP Handler:** Wraps `TelegramReadSeeker` directly in Go's `http.ServeContent(w, r, node.Name, modTime, seeker)`:
  - Automatically handles `Range: bytes=0-`, mid-movie seeks (`Range: bytes=850000000-`), multi-range headers, `206 Partial Content`, `Accept-Ranges: bytes`, and `Content-Type`.
  - When player scrubs timeline from `00:10:00` to `01:15:00`, old prefetch goroutines are cancelled within < 1 ms via `context.CancelFunc`, and a new 16-chunk (8 MB) prefetch wave fires immediately across all bots!
- **External Player Launch:**
  - **Desktop:** Clicking **"Play in VLC"** spawns `vlc <http://127.0.0.1:<port>/stream/<token>/<drive>/<node_id>/<filename>>` (auto-detecting VLC path on Linux/Windows) AND offers 1-click **"Copy Stream URL"** (for MPV/PotPlayer/IINA).
  - **Android:** Invokes Capacitor `ExternalPlayerPlugin` -> `Intent(Intent.ACTION_VIEW)` with `setDataAndType(Uri.parse(streamUrl), "video/*")` -> opens native Android app chooser (VLC, MX Player, MPV, Nova Video Player) cleanly!

## 15.2 Complete API Error Code Reference
| HTTP Status | `error.code` | Trigger Condition | Frontend UX Response |
| :--- | :--- | :--- | :--- |
| `401` | `UNAUTHORIZED` | Missing/invalid `X-Aero-Token` | Prompt re-attach / reload app shell |
| `503` | `OFFLINE_READ_ONLY` | Upload/download/sync attempted while offline | Show subtle offline pill; keep browsing/search active |
| `423` | `VAULT_LOCKED` | Vault endpoint called while Master Key is wiped | Open Vault Unlock modal (Password or Biometric) |
| `403` | `VAULT_INVALID_PASSWORD` | Wrong password or 24-word recovery phrase | Shake input + show error (rate-limited 500ms backoff) |
| `400` | `VAULT_WEAK_PASSWORD` | Password < 10 chars or missing U/L/Digit/Symbol | Highlight unmet criteria live in password meter |
| `429` | `FLOOD_WAIT` | All workers temporarily in Telegram cooldown | Display live countdown timer (`retry_after_sec`) |
| `404` | `NODE_NOT_FOUND` | Invalid or permanently deleted `node_id` | Toast notification + refresh folder view |
| `409` | `CONFLICT_DETECTED` | Multi-device same-node collision during sync | Open side-by-side Conflict Diff Modal |
| `413` | `INPLACE_SIZE_EXCEEDED` | Mounted file edit > configured 25 MB cap | Show copy-locally guidance toast |
| `501` | `MOUNT_UNSUPPORTED_PLATFORM` | Mount called on Android | Hide mount controls completely |
| `503` | `WINFSP_NOT_INSTALLED` | Mount toggled on Windows without WinFsp | Show 1-click WinFsp installer guidance |
| `400` | `CONFIG_IMPORT_INVALID` | Wrong passphrase or corrupt QR / `.aeroconfig` | Show clear decryption failure message |

---

# XVI. FRONTEND SPA ARCHITECTURE (REACT 19 + TS + TAILWIND, 10K+ VIRTUALIZED GRID, RICH PLAYER, OFFLINE MODE)

## 16.1 State Management & Render-Storm Prevention
- **Zero Monolith Contexts:** Split lightweight Zustand stores (or dedicated React contexts) by update frequency:
  1. `useAuthStore` — login status, online/offline status, Supergroup/worker stats (rare updates).
  2. `useVaultStore` — `unlocked`, auto-lock countdown, `visibilitychange` hook (low-frequency).
  3. `useExplorerStore` — active drive (`normal` | `vault`), active folder/category, sort, selection set, search query.
  4. `useTransferStore` — high-frequency WebSocket `transfer.progress` throttled to **max 4 UI renders/sec (250 ms)** via `requestAnimationFrame`/throttle buffer so 10,000-file grid NEVER re-renders while a background upload runs at 500 Mbps!

## 16.2 10,000+ Files 60 FPS Virtualization Architecture
- Uses **`@tanstack/react-virtual`** (`useVirtualizer`) for both **Grid View** (virtualized rows of `N` responsive columns calculated via `ResizeObserver`) and **List/Table View**:
  - Even with **50,000 items**, DOM holds strictly **`<= 60` mounted card elements** at any instant (`overscan: 5`).
  - Fetches 200-item cursor pages seamlessly as user approaches 75% scroll depth.
  - Every `<img>` uses `loading="lazy" decoding="async"` pointing to `/api/v1/thumbs/:drive/:node_id` with crisp shimmer skeletons and instant category-icon fallbacks.
  - Responsive from **360px budget Android screens** (bottom navigation + single/two-column compact grid) up to **4K ultrawide desktop** (collapsible sidebar + inspector panel).

## 16.3 Feature-Rich Built-In Media Player (`ui/src/features/media/`)
1. **Custom Video Player (`VideoPlayerModal.tsx`):**
   - Custom Tailwind overlay controls: Play/Pause (`Space`), `-10s`/`+10s` (`J`/`L` or Left/Right), Speed selector (`0.5x`, `0.75x`, `1x`, `1.25x`, `1.5x`, `2x`), Fullscreen (`F`), Mute (`M`), Volume slider, Picture-in-Picture.
   - **Resume Playback Position:** Automatically restores `node.resume_pos_sec` on open (with clean *"Resumed from 14:22 — Start Over"* chip) and saves progress every 5 seconds & on close via `PUT /api/v1/media/:node_id/progress`.
   - **External `.srt` / `.vtt` Subtitle Support:**
     - Automatically queries `GET /api/v1/media/:node_id/subtitles` for sibling `.srt`/`.vtt` files in the same folder/ZIP (plus lets user attach any local `.srt` file).
     - Lightweight 30-line pure-TS `srtToVtt()` converter converts `.srt` -> WebVTT Blob URL in RAM for native `<track>` rendering (adjustable font size & sync offset!).
   - **Instant Unsupported Codec / VLC Fallback:**
     - Listens to HTML5 `<video>` `onError` (`MEDIA_ERR_SRC_NOT_SUPPORTED`) AND detects MKV/HEVC/AC3 containers proactively.
     - Displays an instant 1-click **"Play in VLC / External Player"** hero button + **"Copy Stream Link"** button (always accessible in top player toolbar too!).
   - **Lazy Thumbnail Capture:** If video had no thumbnail yet (e.g., background PC-Sync without `ffmpeg`), captures first clear frame on `<canvas>` in RAM and posts to `POST /api/v1/thumbs/:drive/:node_id`.
2. **Rich PDF Viewer (`PdfViewerModal.tsx`):**
   - Powered by `pdf.js` (`pdfjs-dist` lazy-loaded via `React.lazy` so initial bundle stays tiny!).
   - Features: virtualized page scrolling, zoom (`50%–300%`, fit-width/fit-page), page-number jump, text selection & copy, document outline/bookmarks, and in-document text search.
3. **Rich Image Lightbox (`ImageViewerModal.tsx`):**
   - Hardware-accelerated pinch/wheel zoom (`1x–5x`), pan drag, 90-degree rotate, left/right arrow & swipe navigation across sibling photos, EXIF/size/dedup metadata drawer, and 1-click download.

## 16.4 Offline Read-Only Mode (`ui/src/components/OfflineBanner.tsx`)
- Go backend continuously emits `net.status` (`online: true/false`).
- When offline:
  - A sleek, non-intrusive amber status pill appears in the top bar: **"Offline Mode — Read-Only"**.
  - **100% Working Offline:** Browse all Normal Drive folders & `.zip` virtual folders, browse Unlocked Vault (from local encrypted `vault_vfs.vdb`), filter by Categories, view Storage Breakdown, run instant full-text search across 10,000+ files, and view all locally cached thumbnails!
  - **Graceful Guard:** Upload, download, streaming, and cloud sync buttons disable gracefully with clear tooltips (*"Reconnect to internet to download/stream"*). Upon reconnect, debounced sync automatically reconciles state!

---

# XVII. ANDROID 14/15/16 ARCHITECTURE (CAPACITOR, `libaerodrive.so`, `dataSync` SERVICE, `BIOMETRIC_STRONG`)

## 17.1 Go Core Packaging on Android (100% W^X & Play/Android 14+ Compliant)
- Android 10+ forbids executing binaries from writable app data directories (`W^X` SELinux policy).
- **Proven Solution:** Cross-compile Go core in GitHub Actions with `GOOS=android GOARCH=arm64 CGO_ENABLED=0` and package it as **`android/app/src/main/jniLibs/arm64-v8a/libaerodrive.so`** with `android:extractNativeLibs="true"` in `AndroidManifest.xml`.
- Android's package installer extracts `libaerodrive.so` into the read-only, SELinux-executable `applicationInfo.nativeLibraryDir`, where `GoEngineService` spawns it cleanly with `--android-mode --ram-cap=64 --data-dir=<filesDir>` and communicates over loopback `127.0.0.1:<port>`!
- **Why Isolated Process Beats `gomobile`:** Full `GOMEMLIMIT` control, zero JNI marshaling bugs, 100% identical Go binary code path as Linux/Windows, and if the UI WebView is closed/killed by Android, `GoEngineService` keeps uploading cleanly!

## 17.2 Android 14/15/16 Foreground Service (`GoEngineService.kt`)
- **Mandatory Manifest Declarations:**
  ```xml
  <uses-permission android:name="android.permission.INTERNET" />
  <uses-permission android:name="android.permission.FOREGROUND_SERVICE" />
  <uses-permission android:name="android.permission.FOREGROUND_SERVICE_DATA_SYNC" />
  <uses-permission android:name="android.permission.POST_NOTIFICATIONS" />
  <uses-permission android:name="android.permission.USE_BIOMETRIC" />

  <application android:allowBackup="false" android:extractNativeLibs="true">
    <service
      android:name=".GoEngineService"
      android:exported="false"
      android:foregroundServiceType="dataSync" />
  </application>
  ```
- **Android 15 `dataSync` 6-Hour Quota Protection:**
  - Android 15 enforces a 6-hour/24-hour runtime cap on `dataSync` foreground services.
  - Therefore, `GoEngineService` elevates to **Foreground Notification Mode ONLY while active transfers or SAF syncs are running** (updating notification every 1s with progress bar + speed + Pause/Cancel actions), and **automatically calls `stopForeground(STOP_FOREGROUND_REMOVE)`** 30 seconds after the transfer queue becomes empty (reverting to lightweight bound service while app UI is open, and stopping cleanly when app is closed & idle)!
- **Android 8+ Notification Channels:**
  - `aerodrive_transfers` (`IMPORTANCE_LOW` — silent progress updates, never spams sound).
  - `aerodrive_alerts` (`IMPORTANCE_DEFAULT` — completion, conflict alerts, flood notices).

## 17.3 Strict `BIOMETRIC_STRONG` Vault Plugin (`VaultBiometricPlugin.kt`)
```kotlin
val promptInfo = BiometricPrompt.PromptInfo.Builder()
    .setTitle("Unlock AeroDrive Vault")
    .setSubtitle("Verify fingerprint to unlock")
    .setAllowedAuthenticators(BiometricManager.Authenticators.BIOMETRIC_STRONG)
    .setNegativeButtonText("Password") // Strictly 8 chars — NEVER overlaps under-display sensors!
    .build()
```
- **Zero OS PIN Fallback:** `DEVICE_CREDENTIAL` is NEVER included in `setAllowedAuthenticators`.
- **Hardware KeyStore Key:** `KeyGenParameterSpec` sets:
  - `KeyProperties.PURPOSE_ENCRYPT | KeyProperties.PURPOSE_DECRYPT`
  - `AES/GCM/NoPadding`, 256-bit
  - `setUserAuthenticationRequired(true)`
  - `setInvalidatedByBiometricEnrollment(true)` (if someone enrolls a new fingerprint in OS settings, hardware key auto-invalidates -> forces Vault Master Password!)
- **Negative Button Handling:** Tapping **`Password`** triggers `onAuthenticationError(ERROR_NEGATIVE_BUTTON)` -> Capacitor immediately focuses AeroDrive's native Vault Master Password input!
- **Stale-Prompt & File-Picker Auto-Lock Guard:**
  - When user opens Android SAF file picker (`ACTION_OPEN_DOCUMENT`), `VaultAutoLockGuard` sets a temporary `pickingFiles = true` flag so returning from the system picker does NOT falsely trigger `onStop` Vault auto-lock!

## 17.4 Android 15/16 Edge-to-Edge Notch, Keyboard & R8 Safety
- **Edge-to-Edge Notch & Status Bar:** `MainActivity.kt` configures `WindowCompat.setDecorFitsSystemWindows(window, false)` and applies `WindowInsetsCompat.Type.systemBars() | displayCutout()` padding cleanly to the root WebView container (avoiding double-inset overlap and preventing top bar from hiding under camera cutouts!).
- **Single IME Keyboard Handling:** Uses `WindowInsetsCompat.Type.ime()` cleanly without conflicting `adjustResize` + CSS `env(keyboard-inset-height)` double-jump bugs.
- **R8/ProGuard Keep Rules:** `proguard-rules.pro` preserves Capacitor plugin classes (`@CapacitorPlugin`, `@PluginMethod`) and biometric/SAF callback signatures so release minified APKs never crash at runtime.

---

# XVIII. LINUX PACKAGING, SMART CONDITIONAL APPIMAGE GPU GUARD & GITHUB ACTIONS CI/CD MATRIX

## 18.1 Smart Conditional Linux AppImage GPU Guard (Zero Blind Hardware Disable!)
**The Problem:**
- On older Ubuntu (20.04/22.04) with outdated WebKitGTK OR Linux systems running **NVIDIA proprietary drivers + Wayland**, WebKitGTK's DMABUF renderer often crashes into a **blank white/black screen** unless `WEBKIT_DISABLE_DMABUF_RENDERER=1` is set.
- **HOWEVER**, blindly forcing `WEBKIT_DISABLE_DMABUF_RENDERER=1` on healthy Intel/AMD GPUs disables hardware acceleration, increases CPU usage, and degrades 60 FPS video/scrolling!

**AeroDrive's Smart Safe Solution (in `packaging/linux/AppRun` + Desktop launcher):**
```bash
#!/bin/sh
HERE="$(dirname "$(readlink -f "$0")")"

# 1. Always respect explicit user environment override
if [ -z "${WEBKIT_DISABLE_DMABUF_RENDERER+x}" ]; then
  SAFE_GPU="0"

  # 2. Check explicit CLI flag (--safe-gpu) or saved config preference
  for arg in "$@"; do
    if [ "$arg" = "--safe-gpu" ]; then
      SAFE_GPU="1"
    fi
  done

  # 3. Detect known-broken WebKitGTK DMABUF combinations ONLY:
  #    (a) NVIDIA proprietary driver + Wayland session
  if [ "${XDG_SESSION_TYPE:-}" = "wayland" ] && [ -e /proc/driver/nvidia/version ]; then
    SAFE_GPU="1"
  fi
  #    (b) Software-only / missing /dev/dri render node (VMs, older systems)
  if [ ! -e /dev/dri/renderD128 ]; then
    SAFE_GPU="1"
  fi

  if [ "$SAFE_GPU" = "1" ]; then
    export WEBKIT_DISABLE_DMABUF_RENDERER=1
  fi
fi

exec "$HERE/usr/bin/aerodrive-desktop" "$@"
```
- **Result:**
  - Healthy Intel/AMD/X11 Linux desktops get **100% full GPU hardware acceleration** (silky 60 FPS scrolling & video).
  - Risky NVIDIA+Wayland, headless/VM, or missing-DRI systems automatically switch to safe software rendering (zero blank screens!).
  - Any user on an unusual distro can toggle **"Safe GPU Mode"** in Settings (or launch `AeroDrive.AppImage --safe-gpu`), OR fall back to `aerodrive --browser` at any time!

## 18.2 GitHub Actions CI/CD Workflows (Zero Local Builds)

### Workflow 1: `.github/workflows/ci.yml` (Every Push & PR)
```yaml
name: AeroDrive CI
on: [push, pull_request]
jobs:
  verify-core:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with: { go-version: '1.23' }
      - name: Enforce <= 300-line Source File Cap
        run: |
          BAD=$(find core/ ui/src/ android/app/src/main/java/ -type f \( -name '*.go' -o -name '*.ts' -o -name '*.tsx' -o -name '*.kt' \) ! -name '*_test.go' -exec awk 'END { if (NR > 300) print FILENAME ": " NR " lines" }' {} +)
          if [ -n "$BAD" ]; then echo "FILE CAP EXCEEDED:"; echo "$BAD"; exit 1; fi
      - name: Go Vet & Race Tests
        working-directory: core
        run: go vet ./... && go test -race -count=1 ./...

  verify-ui:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-node@v4
        with: { node-version: '22', cache: 'npm', cache-dependency-path: 'ui/package-lock.json' }
      - working-directory: ui
        run: npm ci && npx tsc --noEmit && npm run lint && npm run build
```

### Workflow 2: `.github/workflows/release.yml` (On Git Tag `v*.*.*`)
| Job | Runner | Key Steps & Standardized Artifacts | Security Rules |
| :--- | :--- | :--- | :--- |
| **`build-linux`** | `ubuntu-22.04` | Build React UI -> Build Pure-Go `aerodrive-server` (`CGO_ENABLED=0`) + Wails `aerodrive-desktop` -> Package via `nfpm` (`.deb`, `.rpm`, `.pkg.tar.zst`) + `linuxdeploy` (`AppImage` with smart `AppRun` GPU guard).<br>**Artifacts:** `AeroDrive-${VER}-linux-amd64.deb`, `AeroDrive-${VER}-linux-x86_64.rpm`, `AeroDrive-${VER}-linux-x86_64.pkg.tar.zst`, `AeroDrive-${VER}-linux-x86_64.AppImage`, `AeroDrive-${VER}-headless-linux-amd64.tar.gz` | Zero Telegram API keys in env. |
| **`build-windows`** | `windows-latest` | Build React UI -> Build Wails desktop + headless server -> Package NSIS installer + portable zip.<br>**Artifacts:** `AeroDrive-${VER}-windows-x64-Setup.exe`, `AeroDrive-${VER}-windows-x64-portable.zip` | WinFsp dynamically loaded (never bundled blindly). |
| **`build-android`** | `ubuntu-latest` | Setup Go 1.23 + Node 22 + Java 17 + Android SDK -> Compile `GOOS=android GOARCH=arm64 CGO_ENABLED=0` -> place at `android/app/src/main/jniLibs/arm64-v8a/libaerodrive.so` -> `npx cap sync android` -> Decode `ANDROID_KEYSTORE_BASE64` secret -> `./gradlew assembleRelease` -> Verify APK signature.<br>**Artifact:** `AeroDrive-${VER}-android-arm64.apk` (**STRICTLY excludes unsigned/debug APKs on release tags!**) | Uses GitHub Secrets ONLY for Android APK signing (`ANDROID_KEYSTORE_BASE64`, `ANDROID_KEYSTORE_PASSWORD`, `ANDROID_KEY_ALIAS`, `ANDROID_KEY_PASSWORD`) — NEVER Telegram `api_id`/`api_hash`! |
| **`publish-release`** | `ubuntu-latest` | Collect all artifacts -> generate `SHA256SUMS.txt` -> publish GitHub Release with structured release notes & direct download links. | Verify non-empty checksums before publish. |

---

# XIX. COMPREHENSIVE FAILURE MODE, DISASTER RECOVERY & EDGE-CASE MATRIX

| # | Failure / Edge Case | Exact AeroDrive Handling | User Impact / Data Loss |
| :--- | :--- | :--- | :--- |
| **F01** | **Power Cut Mid-Upload (10 GB Folder)** | `normal_vfs.db` WAL rolls back cleanly; already-committed 1.9 GB `.zip` volumes remain 100% valid; uncommitted Telegram parts expire cleanly; job restarts from first uncommitted volume. | **0% loss** on committed volumes |
| **F02** | **Internet Drops at 6.4 GB of 10 GB Download** | `local_transfer_jobs.flushed_bytes` holds exact byte offset; on reconnect, opens final file, seeks to aligned 512 KB boundary, resumes from 6.4 GB without temp files. | **0% wasted data**, 0 SSD temp wear |
| **F03** | **Bot #4 Hits `FLOOD_WAIT_60`** | Bot #4 sleeps exact `61s`; Bots #1–3 & #5–10 seamlessly pick up remaining download chunks / new volumes; UI displays subtle cooldown chip. | Transfer continues smoothly |
| **F04** | **Multi-Bot `FILE_REFERENCE_EXPIRED` / `LOCATION_INVALID`** | Each worker maintains its own RAM `WorkerRefCache` keyed by `(channel_id, message_id)`; refreshes transparently via `channels.getMessages` + `singleflight`. | Invisible to user |
| **F05** | **User Selects 500 Photos as Individual Upload** | `> 20` rule automatically switches to seekable live-stream `.zip` Virtual Folder with clear notice (finishes in ~30s instead of hitting 27-min `20 msgs/min` wall). | Zero `FLOOD_WAIT`, instant individual preview |
| **F06** | **PC SSD Dies / Phone Lost / Fresh Device** | Login Telegram on new device (OTP/QR) -> Auto-discovers `[AeroDrive-v2-Storage]` Supergroup -> Pulls latest Zstd `normal_snap` + `vault_snap.vdb` -> Fetches `#Thumbnails` packs -> Full 10k+ Drive restored in seconds! (Re-import bots via saved `.aeroconfig` or QR.) | **0% data loss** |
| **F07** | **User Forgets Vault Master Password** | Enter **24-word BIP-39 Recovery Phrase** -> Unwraps Master Key -> Set new >=10-char mixed password -> Re-wraps Slot 1 only. | **0% data loss**, 0 files re-uploaded |
| **F08** | **Vault Unlocked on Laptop -> User Walks Away / Switches Tab** | `visibilitychange` / 2-min inactivity timer fires `POST /vault/lock` -> Flushes encrypted `.vdb` -> Closes `:memory:` SQLite -> `memzero`s Master Key -> Revokes Vault VLC tokens -> Unmounts Vault FUSE. | Zero RAM/disk/stream leakage |
| **F09** | **Attacker Steals Telegram Account or Local Disk** | `#Encrypted-Vault` has only random-named `.vault` blobs; `#VFS-Index-Backups` has only AES-256-GCM `.vdb` blobs; local disk has zero plaintext Vault filenames; bot tokens aren't in Telegram! | Vault remains cryptographically opaque |
| **F10** | **Offline Multi-Device Edit (PC + Android)** | Reconnect runs 3-Way Node Merge: non-overlapping files auto-merge silently; exact same-file collisions open side-by-side Conflict Diff Modal (`Local` / `Cloud` / `Both`). | **0% overwrite loss** |
| **F11** | **Deduplicated File Deleted in Folder A** | Trash keeps `ref_count` intact for 30 days; permanent delete drops `ref_count` `2 -> 1`; Folder B copy untouched; Telegram msg deleted ONLY at `ref_count == 0`. | **0% accidental deletion** |
| **F12** | **Ubuntu 20.04 NVIDIA Wayland Blank Screen** | `AppRun` detects NVIDIA+Wayland and enables `WEBKIT_DISABLE_DMABUF_RENDERER=1` automatically; user also has `--safe-gpu` and `--browser` fallback. | Smooth UI on every Linux setup |
| **F13** | **Mounted File > 25 MB Opened for Edit** | FUSE returns `EROFS` + friendly toast advising copy-locally; files `<= 25 MB` succeed in RAM with every-time bandwidth re-upload warning (disableable in Settings). | RAM cap protected, zero surprise data drain |
| **F14** | **Android Enrolls New Fingerprint in OS** | Hardware KeyStore key auto-invalidates (`setInvalidatedByBiometricEnrollment(true)`); app falls back cleanly to Vault Master Password (zero OS PIN bypass!). | Hardware-grade biometric integrity |

---

# XX. VERIFICATION STRATEGY, STRESS TESTS, BENCHMARKS & PHASE-BY-PHASE EXECUTION PLAN

## 20.1 Mandatory Automated Test Suites
1. **`core/config`:** Platform defaults (256 MB / 64 MB), RAM bounds, `AutoZipThreshold == 20`, encrypted credential store round-trip, `.aeroconfig` Argon2id+Zstd+AES-GCM export/import & wrong-passphrase rejection.
2. **`core/vfs`:** Dual DB isolation (`normal_vfs.db` WAL + `:memory:` `vault_vfs.db`), `VACUUM`+Zstd compression ratio assertion (> 50% shrink on realistic 5,000-row DB), individual BLAKE3 `ref_count` dedup, ZERO dedup on `zip_volume`, 30-day Trash preservation + expiry reaper.
3. **`core/telegram`:** Deterministic `FLOOD_WAIT_X` exact `X + 1s` sleep mock test, `3.2s` global `sendMedia` pacer test, Per-Worker `WorkerRefCache` isolation & `FILE_REFERENCE_EXPIRED` `singleflight` refresh test.
4. **`core/pipeline`:** Memory ceiling stress test streaming synthetic 2 GB payload under `GOMEMLIMIT=128MB` asserting peak RSS < cap and **0 files created in temp dir**; interrupted download resume test asserting byte-exact match after artificial drop at 47%.
5. **`core/archive`:** Live-streaming multi-volume `.zip` splitter verified with Go standard `archive/zip.OpenReader`, single-file `STORE` & `DEFLATE` offset extraction accuracy, giant-file-inside-folder seamless split-part fallback, dead-byte Repack integrity.
6. **`core/vault`:** 64 KB ADVC v2 chunked AES-256-GCM encrypt/decrypt, arbitrary mid-file random-access byte seek (including across block boundaries), bit-flip/reorder/truncation tamper rejection, password policy enforcement, 24-word BIP-39 recovery round-trip, `memzero` check.
7. **`core/syncer`:** 10s/30s debounce coalescing, Zstd delta replay, 20-delta snapshot compaction + 3-snapshot retention, non-overlapping multi-device auto-merge, same-node conflict detection.
8. **`ui`:** TypeScript strict compile (`tsc --noEmit`), ESLint, virtualized 10,000-node DOM count assertion (`<= 60` cards mounted), `srtToVtt` parser unit tests, `> 20` file auto-ZIP UX flow test.

## 20.2 Target Performance Benchmarks (v1 Release Gate)
| Metric | Target |
| :--- | :--- |
| Cold Boot to Usable UI (Offline or Online) | `< 400 ms` Desktop / `< 900 ms` Android |
| Browse / Search 10,000+ Files in SQLite | `< 10 ms` query, locked `60 FPS` scroll |
| Peak RAM During 10 GB Upload (Default Cap) | `<= 256 MB` Desktop / `<= 64 MB` Android |
| Temp SSD Bytes Written During 10 GB Upload/Download | **`0 bytes`** |
| 10,000-Thumbnail Rebuild From `#Thumbnails` Packs | `< 5 seconds` on 100 Mbps connection |
| VLC Seek Latency Inside 1.9 GB `.zip` or `.vault` Movie | `< 1.2 seconds` on Bot Pool |
| Local DB Snapshot Compression (`10 MB` SQLite -> Zstd) | `< 100 ms`, output `<= 3.0 MB` |

## 20.3 Phased Build Roadmap (Neon Planner -> Helium Worker Micro-Tasks)
- **Phase 1 — Foundation, Dual VFS & Telegram Core (`T1.1` – `T1.6`):**
  - `T1.1`: Monorepo scaffold + `core/config` validation & defaults.
  - `T1.2`: Dual SQLite VFS (`normal_vfs.db` WAL + `:memory:` `vault_vfs.db` + `VACUUM`/Zstd compression).
  - `T1.3`: Global Adaptive `FLOOD_WAIT` Limiter + `3.2s` `sendMedia` Queue + Per-Worker `WorkerRefCache`.
  - `T1.4`: OS-native encrypted credential store + `gotd/td` Phone/OTP/2FA & QR Login + 4-Topic Supergroup bootstrap.
  - `T1.5`: Hybrid Bot Pool manager (MTProto bot auth + auto-admin promotion) + local QR/`.aeroconfig` export/import.
  - `T1.6`: Core loopback HTTP/WebSocket API server + `X-Aero-Token` security middleware.
- **Phase 2 — RAM Pipeline, 3 Upload Intakes, `.zip` & Thumbnails (`T2.1` – `T2.5`):**
  - `T2.1`: `512 KB` `sync.Pool` BufferPool + `GOMEMLIMIT` + `n..n+32` / `n..n+12` adaptive ring-buffer.
  - `T2.2`: 3 Zero-SSD upload intakes (`upload-paths`, `upload-stream` Browser/SAF) + `> 20` auto-ZIP enforcer + Individual BLAKE3 dedup.
  - `T2.3`: Live-streamed `.zip` (`STORE`/`DEFLATE`) + 1.9 GB independent volume splitter + giant inner-file auto-split.
  - `T2.4`: Parallel out-of-order Download Engine + `flushed_bytes` interrupted download resume + VLC 16-chunk `TelegramReadSeeker`.
  - `T2.5`: Pure-Go image WebP thumbnailer + client-assisted Video/PDF intake + `.atp`/`.vatp` Cloud Thumbnail Packs.
- **Phase 3 — Zero-Knowledge Encrypted Vault (`T3.1` – `T3.3`):**
  - `T3.1`: RAM Master Key (`memzero`), Argon2id password policy, 24-word BIP-39 setup/recovery/change-password.
  - `T3.2`: Single-file ADVC v2 64 KB Chunked AES-256-GCM streaming encryptor & O(1) seekable decryptor.
  - `T3.3`: Encrypted `vault_vfs.vdb` disk/cloud lifecycle + auto-lock timer + tab-switch/lock revocation.
- **Phase 4 — Sync, Trash, Repack & Complete React UI (`T4.1` – `T4.6`):**
  - `T4.1`: Debounced 10s/30s `VACUUM`+Zstd Delta+Snapshot Sync + 3-Way Merge + Conflict Diff API.
  - `T4.2`: 30-day Trash reaper + `ref_count` permanent delete + Dead-Byte Zero-SSD Archive Repack engine.
  - `T4.3`: React SPA core shell: 3-step `api_id` guided onboarding, OTP/2FA/QR login, Offline Read-Only banner, Sidebar + Storage stats.
  - `T4.4`: 10k+ `@tanstack/react-virtual` Grid/List explorer, Uploader (`> 20` auto-ZIP + client `<video>`/`pdf.js` thumb capture), Live Transfer Drawer.
  - `T4.5`: Rich Media Suite (Video player with `.srt`/Resume/VLC fallback, `pdf.js` PDF viewer, Image lightbox) + Vault Unlock/24-word UI.
  - `T4.6`: Settings UI (RAM caps, local-only Bots + QR/`.aeroconfig`, Repack %, Auto-lock, Mount warning toggle) + Conflict Diff Modal.
- **Phase 5 — PC Sync & Hybrid Smart Desktop Mount (`T5.1` – `T5.3`):**
  - `T5.1`: Desktop `fsnotify` folder watcher + `.aeroignore` + optional system `ffmpeg` RAM pipe.
  - `T5.2`: Pure-Go Linux `hanwen/go-fuse/v2` mount + 0-idle RAM LRU + 25 MB in-place edit + every-time warning.
  - `T5.3`: Windows dynamic `cgofuse` WinFsp mount + Wails Desktop wrapper + Smart Linux GPU guard.
- **Phase 6 — Android APK & GitHub Actions CI Release (`T6.1` – `T6.4`):**
  - `T6.1`: Capacitor Android setup + `GoEngineService.kt` (`dataSync` auto-stop) + `libaerodrive.so` (`extractNativeLibs=true`).
  - `T6.2`: `VaultBiometricPlugin.kt` (`BIOMETRIC_STRONG`, `Password` button) + `SAFSyncPlugin.kt` + `ExternalPlayerPlugin.kt`.
  - `T6.3`: Android 15/16 edge-to-edge notch insets + single IME keyboard resize + R8/ProGuard rules.
  - `T6.4`: `.github/workflows/ci.yml` & `release.yml` (`.deb`, `.rpm`, `.pkg.tar.zst`, `AppImage`, Windows `.exe`/`.zip`, Signed Release `.apk`, `SHA256SUMS.txt`).

---

*End of `BLUEPRINT.md` v2.0 — AeroDrive Master Engineering Bible.*
