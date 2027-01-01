# CONTRACTS.md — AeroDrive API, WebSocket, Error & Dual-DB Contracts (v2)

> Single source of truth connecting `core/` (Go), `ui/` (React/TS), and `android/` (Kotlin). Update this file FIRST before changing any endpoint, JSON field, WebSocket event, or SQLite schema.

---

## 1. Local Server, Auth & Security Contract
- **Base URL:** `http://127.0.0.1:<port>/api/v1` (default port `18490`, dynamic fallback if busy).
- **Mandatory Header:** `X-Aero-Token: <64-hex-char per-launch random token>` on EVERY REST call.
- **CORS:** Strictly loopback origin matching active frontend only (zero `*` wildcard).
- **WebSocket:** `ws://127.0.0.1:<port>/api/v1/ws?token=<token>`.
- **VLC / Media Stream URL:** `http://127.0.0.1:<port>/stream/<stream_token>/<drive>/<node_id>/<filename>`
  - Supports HTTP `Range: bytes=start-end` -> `206 Partial Content`.
  - Stream token is scoped to a single `node_id` (default TTL 1 hour; immediately revoked on `POST /vault/lock` if `drive == "vault"`).
- **Standard Error JSON:**
```json
{
  "error": {
    "code": "VAULT_LOCKED",
    "message": "Vault is locked. Unlock to access.",
    "retry_after_sec": 0
  }
}
```
- **Standard Error Codes:** `UNAUTHORIZED`, `OFFLINE_READ_ONLY`, `VAULT_LOCKED`, `VAULT_INVALID_PASSWORD`, `VAULT_WEAK_PASSWORD`, `FLOOD_WAIT`, `FILE_REFERENCE_EXPIRED`, `NODE_NOT_FOUND`, `CONFLICT_DETECTED`, `INPLACE_SIZE_EXCEEDED`, `MOUNT_UNSUPPORTED_PLATFORM`, `WINFSP_NOT_INSTALLED`, `CONFIG_IMPORT_INVALID`, `RAM_BUDGET_EXCEEDED`.

---

## 2. Core REST API Endpoints

### 2.1 Auth, Credentials, QR Login & Local Config Transfer
| Method | Endpoint | Request Body / Query | Response Body |
| :--- | :--- | :--- | :--- |
| `GET` | `/auth/status` | — | `{ "has_credentials": bool, "logged_in": bool, "online": bool, "user_phone_masked": string, "supergroup_id": int64, "topics": { "normal": int, "vault": int, "vfs": int, "thumbs": int }, "worker_mode": "single"|"bot_pool", "bot_count": int }` |
| `POST` | `/auth/credentials` | `{ "api_id": int, "api_hash": string }` | `{ "saved_encrypted": true }` *(saved in OS secure store; never plaintext)* |
| `POST` | `/auth/login/phone` | `{ "phone": string }` | `{ "phone_code_hash": string, "step": "otp" }` |
| `POST` | `/auth/login/verify` | `{ "code": string, "password_2fa"?: string }` | `{ "logged_in": bool, "needs_2fa": bool }` |
| `POST` | `/auth/login/qr/start` | — | `{ "qr_uri": "tg://login?token=...", "expires_at": int64 }` |
| `GET` | `/auth/login/qr/poll` | — | `{ "status": "pending"|"needs_2fa"|"logged_in"|"expired" }` |
| `POST` | `/auth/bootstrap-group` | `{ "group_title"?: "AeroDrive Storage" }` | `{ "supergroup_id": int64, "topics": {...} }` |
| `POST` | `/auth/bots` | `{ "tokens": string[] }` | `{ "valid_bots": [{ "id": int64, "username": string, "is_admin": bool }], "errors": string[] }` *(stored locally encrypted only)* |
| `POST` | `/config/export` | `{ "passphrase": string, "include_bots": bool, "include_api_creds": bool, "format": "file"|"qr" }` | Binary `.aeroconfig` OR `{ "qr_chunks": string[], "chunk_count": int }` *(NEVER exports MTProto `auth_key` sessions)* |
| `POST` | `/config/import` | `{ "passphrase": string, "payload_b64": string }` | `{ "imported_bots": int, "imported_settings": bool, "reinit_required": bool }` |

### 2.2 VFS Browser, Categories, Playback State & Offline Search
*(All read routes work seamlessly when `online == false` via Offline Read-Only Mode.)*
| Method | Endpoint | Request Body / Query | Response Body |
| :--- | :--- | :--- | :--- |
| `GET` | `/nodes` | `?drive=normal|vault&parent_id=<id>&category=all|photos|videos|docs|audio|archives&trashed=false&cursor=<str>&limit=200&sort=name|size|updated_at&dir=asc|desc` | `{ "items": [NodeDTO], "next_cursor": string|null, "total_count": int, "offline": bool }` |
| `GET` | `/nodes/search` | `?drive=normal|vault&q=<query>&limit=100` | `{ "items": [NodeDTO], "offline": bool }` |
| `POST` | `/nodes/folder` | `{ "drive": "normal"|"vault", "parent_id": string|null, "name": string }` | `{ "node": NodeDTO }` |
| `PATCH` | `/nodes/:id` | `{ "drive": "normal"|"vault", "name"?: string, "parent_id"?: string|null }` | `{ "node": NodeDTO }` |
| `DELETE` | `/nodes/:id` | `?drive=normal|vault&permanent=false` | `{ "trashed": bool, "deleted_permanently": bool, "dead_bytes_pct"?: float }` |
| `POST` | `/nodes/:id/restore` | `{ "drive": "normal"|"vault" }` | `{ "node": NodeDTO }` |
| `POST` | `/trash/empty` | `{ "drive": "normal"|"vault" }` | `{ "purged_nodes": int, "telegram_msgs_deleted": int, "repack_recommended_blobs": string[] }` |
| `GET` | `/stats/storage` | `?drive=normal|vault|all` | `{ "total_bytes": int64, "dedup_saved_bytes": int64, "dead_bytes": int64, "by_category": { "photos": int64, "videos": int64, "docs": int64, "audio": int64, "archives": int64, "other": int64 } }` |
| `PUT` | `/media/:node_id/progress` | `{ "drive": "normal"|"vault", "position_sec": float, "duration_sec": float }` | `{ "saved": true }` *(persists Resume Playback Position)* |
| `GET` | `/media/:node_id/subtitles` | `?drive=normal|vault` | `{ "tracks": [{ "node_id": string, "name": string, "format": "srt"|"vtt" }] }` *(auto-discovers sibling `.srt`/`.vtt` files)* |

### 2.3 Transfers (3 Zero-SSD Upload Intakes, Resume Downloads, Stream & Repack)
| Method | Endpoint | Request Body / Headers | Response Body |
| :--- | :--- | :--- | :--- |
| `POST` | `/transfers/upload-paths` | **Intake 1 (Desktop Native):** `{ "drive": "normal"|"vault", "parent_id": string|null, "local_paths": string[], "mode": "individual"|"zip_folder", "zip_name"?: string, "client_thumbs"?: { "<rel_path>": "<base64_webp>" } }` *(Backend auto-forces `"zip_folder"` if `len(local_paths) > 20`)* | `{ "job_id": string, "effective_mode": "individual"|"zip_folder", "auto_zipped_notice": bool }` |
| `POST` | `/transfers/upload-stream` | **Intake 2 & 3 (Browser Mode & Android SAF):** `Content-Type: multipart/mixed` OR raw binary stream with headers `X-Aero-Drive`, `X-Aero-Parent-Id`, `X-Aero-Mode`, `X-Aero-Rel-Path`, `X-Aero-File-Size`, `X-Aero-Batch-Id`, `X-Aero-Thumb-Webp-B64` (piped straight into Go RAM ring-buffer, zero temp files!) | `{ "job_id": string, "node_id": string, "dedup_hit": bool }` |
| `POST` | `/transfers/download` | `{ "drive": "normal"|"vault", "node_ids": string[], "dest_dir": string }` | `{ "job_id": string, "status": "queued" }` |
| `POST` | `/transfers/:job_id/control` | `{ "action": "pause"|"resume"|"cancel" }` | `{ "job_id": string, "status": string, "resumed_from_bytes"?: int64 }` |
| `GET` | `/transfers` | — | `{ "jobs": [TransferJobDTO], "ram_used_bytes": int64, "ram_cap_bytes": int64 }` |
| `POST` | `/nodes/:id/stream-link` | `{ "drive": "normal"|"vault", "ttl_sec"?: 3600 }` | `{ "url": string, "vlc_uri": string, "expires_at": int64 }` |
| `GET` | `/thumbs/:drive/:node_id` | — | Binary `image/webp` (from local LRU cache or fetched from `#Thumbnails` pack; works offline if cached) |
| `POST` | `/thumbs/:drive/:node_id` | Raw `image/webp` (<= 32 KB) | `{ "queued_for_pack": true }` *(lazy capture for PC-Sync videos on first open)* |
| `POST` | `/blobs/:blob_id/repack` | `{ "drive": "normal"|"vault" }` | `{ "job_id": string, "estimated_reclaim_bytes": int64 }` |

### 2.4 Vault Security
| Method | Endpoint | Request Body | Response Body |
| :--- | :--- | :--- | :--- |
| `GET` | `/vault/status` | — | `{ "initialized": bool, "unlocked": bool, "auto_lock_sec": int, "lock_on_tab_switch": bool, "biometric_enabled": bool }` |
| `POST` | `/vault/setup` | `{ "password": string }` | `{ "mnemonic_24": string, "initialized": true }` *(displayed once; creates encrypted `vault_vfs.vdb`)* |
| `POST` | `/vault/unlock` | `{ "password"?: string, "mnemonic_24"?: string, "biometric_unwrapped_mk_b64"?: string }` | `{ "unlocked": true, "nodes_loaded": int }` *(loads `vault_vfs.vdb` into Go `:memory:` SQLite)* |
| `POST` | `/vault/lock` | — | `{ "unlocked": false }` *(flushes encrypted `.vdb`, destroys `:memory:` DB, `memzero`s MK, revokes Vault stream tokens)* |
| `POST` | `/vault/change-password` | `{ "current_password"?: string, "mnemonic_24"?: string, "new_password": string }` | `{ "changed": true }` |

### 2.5 VFS Sync, PC Sync, Desktop Mount & Settings
| Method | Endpoint | Request Body | Response Body |
| :--- | :--- | :--- | :--- |
| `POST` | `/vfs/sync` | `{ "drive": "normal"|"vault"|"both", "direction": "pull"|"push"|"auto" }` | `{ "status": "synced"|"conflict"|"offline", "local_rev": int64, "remote_rev": int64, "conflicts"?: [ConflictDTO] }` |
| `POST` | `/vfs/conflicts/resolve` | `{ "drive": "normal"|"vault", "resolutions": [{ "node_id": string, "choice": "local"|"cloud"|"both" }] }` | `{ "resolved": int }` |
| `GET` / `PUT` | `/settings` | `SettingsDTO` | `SettingsDTO` |
| `GET` / `POST` / `DELETE` | `/pcsync/rules` | `{ "local_dir": string, "remote_parent_id": string|null, "drive": "normal"|"vault", "direction": "upload"|"two_way" }` | `{ "rules": [SyncRuleDTO] }` |
| `POST` | `/mount/toggle` | `{ "enabled": bool, "mount_point": string, "drive": "normal"|"vault" }` | `{ "mounted": bool, "mount_point": string, "driver": "go-fuse-pure"|"winfsp" }` *(Desktop only; `501` on Android)* |

---

## 3. Shared DTO Shapes
```ts
export interface NodeDTO {
  id: string;                     // UUIDv7
  drive: "normal" | "vault";
  parent_id: string | null;
  name: string;
  kind: "folder" | "file" | "zip_virtual_folder";
  mime_type: string;
  category: "photos" | "videos" | "docs" | "audio" | "archives" | "other";
  size_bytes: number;
  blob_id: string | null;
  inner_offset: number;
  inner_comp_size: number;
  inner_method: 0 | 8;            // 0=STORE, 8=DEFLATE
  thumb_available: boolean;
  resume_pos_sec: number;         // Video/Audio saved playback timestamp
  is_trashed: boolean;
  trashed_at: number | null;
  created_at: number;
  updated_at: number;
}

export interface SettingsDTO {
  ram_cap_mb: number;                     // Default: 256 desktop, 64 android
  worker_mode: "single" | "bot_pool";
  single_workers: number;                 // Default: 4 (max 6)
  bot_workers: number;                    // Default: 10 (max 20)
  repack_threshold_pct: number;           // Default: 30 (5..90)
  vfs_debounce_idle_sec: number;          // Default: 10
  vfs_checkpoint_sec: number;             // Default: 30
  vault_auto_lock_sec: number;            // Default: 120 (2 min)
  vault_lock_on_tab_switch: boolean;      // Default: true
  mount_inplace_max_mb: number;           // Default: 25 (10..50)
  mount_inplace_warn_enabled: boolean;    // Default: true (every-time warning until disabled)
  mount_open_drawer_on_drop: boolean;     // Default: false
  safe_gpu_render_mode: "auto" | "force_disable_dmabuf" | "force_hardware";
}
```

---

## 4. WebSocket Events (`/api/v1/ws`)
Every frame: `{ "type": string, "ts": number, "payload": object }`
- `net.status`: `{ online: bool }`
- `transfer.progress`: `{ job_id, drive, direction, bytes_done, bytes_total, flushed_bytes, speed_bps, active_workers, ram_used_bytes, status }`
- `transfer.flood_wait`: `{ worker_id, wait_sec, resume_at }`
- `vfs.sync_state`: `{ drive, state: "idle"|"syncing"|"conflict"|"offline"|"error", local_rev, remote_rev }`
- `vault.locked`: `{ reason: "manual"|"timeout"|"tab_switch"|"screen_lock" }`
- `mount.inplace_warning`: `{ node_id, filename, size_bytes, message }` *(fired EVERY time if `mount_inplace_warn_enabled == true`)*
- `storage.repack_alert`: `{ drive, blob_id, folder_name, dead_bytes, total_bytes, dead_pct }`

---

## 5. Dual SQLite VFS Schema (Identical Table Structure in BOTH `normal_vfs.db` & `:memory:` `vault_vfs.db`)

- **`normal_vfs.db`:** Opened on disk with `PRAGMA journal_mode=WAL; PRAGMA synchronous=NORMAL; PRAGMA foreign_keys=ON; PRAGMA temp_store=MEMORY;`.
- **`vault_vfs.db`:** Stored on disk & Telegram ONLY as AES-256-GCM + Zstd encrypted `.vdb` blob; decrypted into `file::memory:?cache=private` ONLY while Vault is unlocked (`PRAGMA foreign_keys=ON;`).

```sql
CREATE TABLE meta (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL
); -- revision_id, base_rev, supergroup_id, topic_ids, (vault_header_json stored in normal meta/local vault.hdr)

-- NOTE: NO access_hash or file_reference column here!
-- Each MTProto worker resolves & caches its own access_hash/file_reference in RAM from (channel_id, message_id).
CREATE TABLE blobs (
  id TEXT PRIMARY KEY,
  kind TEXT NOT NULL CHECK(kind IN ('single','zip_volume','split_part')),
  blake3_hash TEXT,               -- STRICTLY ONLY for kind='single' (individual file dedup; NULL for zip_volume)
  channel_id INTEGER NOT NULL,
  topic_id INTEGER NOT NULL,
  message_id INTEGER NOT NULL,
  total_bytes INTEGER NOT NULL,
  dead_bytes INTEGER NOT NULL DEFAULT 0,
  ref_count INTEGER NOT NULL DEFAULT 1,
  is_encrypted INTEGER NOT NULL DEFAULT 0,
  enc_header BLOB,                -- 64-byte ADVC header metadata for .vault blobs
  created_at INTEGER NOT NULL
);
CREATE UNIQUE INDEX idx_blobs_dedup_single
  ON blobs(blake3_hash)
  WHERE kind = 'single' AND blake3_hash IS NOT NULL;

CREATE TABLE nodes (
  id TEXT PRIMARY KEY,
  parent_id TEXT REFERENCES nodes(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  kind TEXT NOT NULL CHECK(kind IN ('folder','file','zip_virtual_folder')),
  mime_type TEXT NOT NULL DEFAULT 'application/octet-stream',
  category TEXT NOT NULL DEFAULT 'other',
  size_bytes INTEGER NOT NULL DEFAULT 0,
  blob_id TEXT REFERENCES blobs(id),
  part_group_id TEXT,
  inner_offset INTEGER NOT NULL DEFAULT 0,
  inner_comp_size INTEGER NOT NULL DEFAULT 0,
  inner_method INTEGER NOT NULL DEFAULT 0, -- 0=STORE, 8=DEFLATE
  thumb_pack_msg_id INTEGER,
  thumb_offset INTEGER DEFAULT 0,
  thumb_size INTEGER DEFAULT 0,
  resume_pos_sec REAL NOT NULL DEFAULT 0,
  is_trashed INTEGER NOT NULL DEFAULT 0,
  trashed_at INTEGER,
  revision INTEGER NOT NULL DEFAULT 1,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE INDEX idx_nodes_browse ON nodes(parent_id, is_trashed, name);
CREATE INDEX idx_nodes_category ON nodes(category, is_trashed);

CREATE TABLE split_parts (
  part_group_id TEXT NOT NULL,
  part_index INTEGER NOT NULL,
  blob_id TEXT NOT NULL REFERENCES blobs(id),
  part_bytes INTEGER NOT NULL,
  PRIMARY KEY (part_group_id, part_index)
);

CREATE TABLE delta_log (
  seq INTEGER PRIMARY KEY AUTOINCREMENT,
  op TEXT NOT NULL,               -- INSERT_NODE, UPDATE_NODE, DELETE_NODE, UPSERT_BLOB, DELETE_BLOB, UPSERT_SPLIT
  entity_id TEXT NOT NULL,
  payload_json TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  synced_msg_id INTEGER           -- NULL until Zstd-pushed to #VFS-Index-Backups
);

-- Local-only table (NOT synced to Telegram) in normal_vfs.db for interrupted download resume & PC sync state
CREATE TABLE local_transfer_jobs (
  job_id TEXT PRIMARY KEY,
  drive TEXT NOT NULL,
  direction TEXT NOT NULL CHECK(direction IN ('upload','download','repack')),
  node_id TEXT,
  dest_path TEXT,
  total_bytes INTEGER NOT NULL,
  flushed_bytes INTEGER NOT NULL DEFAULT 0, -- Exact sequential bytes written to final dest_path for resume!
  status TEXT NOT NULL,
  updated_at INTEGER NOT NULL
);
```


## v0.9.0-rc2 Contract Updates
- `POST /api/v1/transfers/{jobId}/cancel` — cancels an active upload/directory/ZIP transfer context cleanly.
- `POST /api/v1/transfers/download` — streams a node directly to the desktop `~/Downloads` folder (no browser blob RAM limit).
- `POST /api/v1/transfers/upload` — auto-splits single files `> 1.9 GB` into multipart `file_part` chunks with stall watchdog.
- `POST /api/v1/vault/setup` — pulls cloud `#Vault-VFS-Backups` first (6-topic architecture; zero `#VFS-Index-Backups` fallback) and returns `409 Conflict` if an existing Vault header is found.
- Write routes return `503 OFFLINE_READ_ONLY` while `offline_mode: true`.
- `POST /api/v1/nodes/copy` — recursively copies files and folders, isolating `part_group_id` for multipart files without duplicating `file_part` rows.
- `GET /api/v1/stream/{nodeId}` — sets `X-Content-Type-Options: nosniff`, `Content-Security-Policy: sandbox; default-src 'none'`, and `Content-Disposition: attachment` for HTML/SVG/JS/XML; sets `Cache-Control: no-store, private` for all Vault streams and thumbnails.

## v0.9.0-rc3 Additions
- `POST /api/v1/stream/ticket` — Issues short-lived (5m) HMAC node-scoped `?ticket=` for `/api/v1/stream/{drive}/{nodeId}` and `/api/v1/thumbs/{drive}/{nodeId}` (`#13`).
- `POST /api/v1/vault/change-password` — Re-wraps Vault master key via `crypto.ChangePassword` using current password or 24-word mnemonic without re-uploading files (`#16`).
- `POST /api/v1/nodes/copy` — Supports transaction-wrapped recursive folder copy (`copyNodeRecursive`, max depth 32) with cycle guard (`400 INVALID_COPY_TARGET`) and `blobs.ref_count` increments (`#27`).

## v0.9.0-rc12 Phase 1 Additions
- `POST /api/v1/transfers/check-dedup` — 2-step pre-upload BLAKE3 dedup check for Normal drive: without `blake3_hash` returns `200 { deduped: false, size_match: bool }`; with `blake3_hash` returns `201 { deduped: true, node_id, name }` (zero bytes uploaded) or `200 { deduped: false }`.
- `POST /api/v1/transfers/download-batch` — Streams multiple files / recursively expanded folders to `~/Downloads` as `mode: "zip" | "individual"` with live `transfer.progress` WS events.
- `POST /api/v1/pcsync/repack` — Consolidates >=2 individual files in a watched PC sync folder into 1 `zip_volume` bundle in the background (`202 { status: "running" }` or `200 { status: "nothing_to_repack" }`).
- `POST /api/v1/repack/folder/{nodeId}` — Repacks any `zip_folder` (removes deleted bloat) or loose Normal-drive folder (refuses drive roots).
- `GET /api/v1/transfers/download-batch-zip` — Streams requested files/folders as `application/zip` over HTTP with zero local disk writes (Android MediaStore compatible).
- WS `network.status`: `{ online: bool, offline_mode: bool }` emitted by `StartNetMonitor`.

## v0.9.0-rc15 Phase 2 Additions
- `AppConfig.local_cache_cap_mb` (`int`, default `64`, clamped `16..512`) — Configurable Normal-Drive-only thumbnail disk LRU cache cap; live-applied on `PATCH /api/v1/config` and included in `.aeroconfig` export/import. `GET /api/v1/health` exposes `local_cache_cap_mb` and `local_cache_used_bytes`.
- `AppConfig.accent_color` — Accepts preset names (`cyan`, `indigo`, `emerald`, `violet`, `rose`, `amber`, `blue`, `slate`) OR any valid `#RRGGBB` hex string (normalized to lowercase).
- `POST /api/v1/system/purge-ram` — Authed endpoint that triggers immediate `packCache` cleanup + `runtime.GC()` + `debug.FreeOSMemory()` and returns `{ "ok": true }`.
