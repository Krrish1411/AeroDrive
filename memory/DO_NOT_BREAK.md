# DO_NOT_BREAK.md — AeroDrive Hard Invariants (Max 60 Lines)

> NEVER violate any rule below. Keep strictly <= 60 lines. Completed features belong in `memory/FEATURES_DONE.md`.

## 1. Zero-SSD-Wear, RAM Caps & Resume
- **ZERO temp files on SSD/disk** during individual upload, AES encryption, thumbnailing, or download assembly (multi-file seekable `.zip` bundling uses a `0600` ephemeral temp container strictly removed via `defer os.Remove` after extracting `DataOffset()`). Downloads flush sequentially to final path; resume via `flushed_bytes` seek.
- Enforce `GOMEMLIMIT` + bounded `sync.Pool` of exact **512 KB** (`524288` B) buffers. Default caps: **256 MB Desktop / 64 MB Android** (user-configurable).
- Adaptive lookahead ring-buffer required (`n..n+32` Desktop, `n..n+12` Android, 16-chunk VLC prefetch).

## 2. Telegram API, Multi-Bot & Credential Safety
- Auto-split every file / `.zip` volume at **<= 1.9 GB** (`1900 MiB` safety margin).
- **> 20 files selected** MUST auto-bundle into a seekable `.zip` virtual folder with notice (protects 20 msgs/min limit).
- **NEVER brute-retry `FLOOD_WAIT_X` / `FLOOD_PREMIUM_WAIT_X`.** Sleep exact `X + 1s`; throttle `sendMedia` to **<= 1 msg / 3.2s**.
- **NEVER share `access_hash` / `file_reference` across User and Bot sessions.** Store permanent `(channel_id, topic_id, message_id)` in SQLite; resolve/cache per-worker in RAM.
- **ZERO hardcoded/GitHub-Secret Telegram `api_id`/`api_hash`.** Encrypt creds & bot tokens locally via OS secure store. **Bot tokens NEVER sync to Telegram** (transfer ONLY via local QR / `.aeroconfig`).

## 3. Vault Isolation & Zero-Leakage
- **Dual DB Isolation:** `normal_vfs.db` (disk WAL) and `vault_vfs.db` (AES-256-GCM `.vdb` on disk/cloud, decrypted ONLY into Go RAM `:memory:` SQLite while unlocked). Zero plaintext Vault filenames on SSD or Telegram.
- 256-bit Master Key lives strictly in Go RAM; `memzero` + wipe `:memory:` DB on lock/auto-lock/tab-switch.
- Single `.vault` file per `<= 1.9 GB` volume using 64 KB internal AES-256-GCM blocks. Password >= 10 chars (U/L/Digit/Sym, Argon2id) + 24-word BIP-39 recovery.
- Android Biometric: `BIOMETRIC_STRONG` ONLY (NO `DEVICE_CREDENTIAL`), negative button strictly **`Password`**.

## 4. VFS Compression, Dedup & Trash
- Compress all VFS snapshots & deltas via **`VACUUM` + Pure-Go Zstd** (`klauspost/compress/zstd`). Debounced 10s idle / 30s checkpoint sync.
- **BLAKE3 Deduplication is STRICTLY individual files ONLY** — ZERO folder/ZIP dedup. Isolate Normal & Vault namespaces.
- Soft-delete (30-day Trash) MUST NOT decrement `ref_count`. Decrement ONLY on permanent delete; remove Telegram msg ONLY when `ref_count == 0`.

## 5. Platform, Mount & Code Caps
- Native Mount is **Desktop-only** (Linux Pure-Go `hanwen/go-fuse/v2`, Windows dynamic WinFsp). In-place edit cap **25 MB** (10–50 MB) with **every-time warning** toggleable off in Settings.
- Linux AppImage MUST NOT blindly force `WEBKIT_DISABLE_DMABUF_RENDERER=1` on healthy GPUs (conditional risky-GPU detection / `--safe-gpu` only).
- Android: `libaerodrive.so` (`extractNativeLibs=true`), `foregroundServiceType="dataSync"` auto-stopped when idle, edge-to-edge notch insets.
- Every source file strictly **<= 300 lines** (target <= 250).
