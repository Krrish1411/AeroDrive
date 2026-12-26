# PROJECT_MAP.md — AeroDrive (Max 80 Lines)

## Tech Stack
- **Backend (`backend/`):** Go 1.23+ (`gotd/td` MTProto, `modernc.org/sqlite` Pure Go WAL + `:memory:`, `klauspost/compress/zstd`, `zeebo/blake3`, `argon2id`, `bip39`, `fsnotify`, Linux `hanwen/go-fuse/v2` Pure Go, Windows `cgofuse` WinFsp)
- **Frontend (`frontend/`):** React 19 + TypeScript + Tailwind CSS + `@tanstack/react-virtual` + `pdf.js`
- **Desktop Shell:** Wails v2/v3 (Windows + Linux `.deb`, `.rpm`, Arch `.pkg.tar.zst`, `AppImage` with smart GPU fallback) + Local Browser Mode (`127.0.0.1`)
- **Android Shell:** Capacitor + Go ARM64 `libaerodrive.so` (`extractNativeLibs=true`) in `dataSync` Foreground Service + SAF Sync + `BIOMETRIC_STRONG`
- **CI/CD:** GitHub Actions only (zero local builds; APK signing via GitHub Secrets only — NEVER Telegram keys)

## Folder Structure (`backend/` + `frontend/` canonical)
```text
aerodrive/
├── AGENTS.md                   # AI execution & auto-memory sync protocol
├── BLUEPRINT.md                # Exhaustive v2 technical master blueprint
├── docs/
│   ├── NON_CODER_BLUEPRINT.md  # Plain-language deep architecture guide
│   └── USER_CONVERSATION.md    # Complete ideation & locked-decision log
├── memory/                     # Token-capped AI context files
│   ├── PROJECT_MAP.md          # This file (<= 80 lines)
│   ├── DO_NOT_BREAK.md         # Hard invariants (<= 60 lines)
│   ├── CONTRACTS.md            # REST/WS API, 3 Upload Intakes, Dual DB DDL
│   ├── DECISIONS.md            # 1-line locked decision log
│   ├── STATE.md                # Phase roadmap & next 3 tasks (<= 40 lines)
│   ├── CURRENT_TASK.md         # Neon -> Helium single micro-task handoff
│   ├── FEATURES_DONE.md        # Verified completed user features
│   └── CHANGELOG.md            # Top-prepended rolling log (keep last 25)
├── backend/                    # Go Core Engine (all platforms)
│   ├── go.mod                  # Module github.com/krrish1411/aerodrive/backend
│   ├── cmd/aerodrive/          # CLI / server entrypoint (main.go)
│   ├── cmd/aerodrive-desktop/  # Wails desktop wrapper + smart GPU flags
│   └── internal/
│       ├── config/             # Runtime caps, paths (0700), atomic config.json (0600)
│       ├── secrets/            # OS-encrypted creds, local bot tokens, .aeroconfig
│       ├── tg/                 # gotd/td auth (OTP/2FA/QR), Bot Pool, ref cache, limiter
│       ├── engine/             # 512KB RAM pool, ReorderRing, intakes, ZIP splitter, repack
│       ├── crypto/             # ADVC v2 64KB AES-256-GCM, Argon2id, BIP-39, VaultKeyHolder
│       ├── thumbs/             # Pure-Go img WebP + client-assisted vid/pdf + .atp/.vatp packs
│       ├── vfs/                # Dual SQLite (normal_vfs.db + vault :memory:), BLAKE3, 30d Trash
│       ├── syncer/             # VACUUM + Zstd 10s/30s Delta+Snapshot sync + Conflict Diff
│       ├── pcsync/             # fsnotify desktop watcher + Android SAF intake bridge
│       ├── mount/              # Desktop-only mount (Linux go-fuse Pure Go, Win cgofuse)
│       ├── api/                # Loopback HTTP REST, Stream Range, WS, Offline, PCSync, Sync
├── frontend/                   # React + TS + Tailwind SPA (10k+ virtualized)
│   ├── src/api/                # Typed client strictly matching memory/CONTRACTS.md
│   ├── src/components/         # Virtualized grid, Uploader (>20 auto-zip), Transfer drawer, Offline banner
│   ├── src/features/auth/      # 3-step api_id guide, OTP/2FA, QR login, QR/.aeroconfig transfer
│   ├── src/features/vault/     # Unlock modal, 24-word setup, Auto-lock timer
│   ├── src/features/media/     # Rich Video (+SRT/Resume/VLC fallback), PDF.js, Image viewer
│   └── src/features/settings/  # RAM cap, Bots (local-only), Repack %, Mount warning toggle
├── desktop/                    # Native Wails v2 shell (WebKitGTK 4.1 / WebView2)
│   ├── main.go, engine_proc.go # Embeds dist, spawns server, injects __AERODRIVE_CONFIG__
│   └── proc_{unix,windows}.go  # Graceful SIGTERM / HideWindow: true
├── packaging/                  # linux/{AppRun,nfpm.yaml,aerodrive.{desktop,png}}, windows/aerodrive.nsi
├── android/                    # Capacitor 8 Gradle project + Kotlin native bridge
│   └── app/src/main/           # AndroidManifest, network_security_config, MainActivity,
│       └── java/.../aerodrive/ # AeroDriveService, EngineBridge, VaultBiometric, SafTransfer
└── .github/workflows/          # ci.yml (tests + 300-line check) & release.yml
```

## How Parts Connect
1. **Frontend (`frontend/`)** calls `backend/internal/api` over `127.0.0.1:<port>` with per-launch `X-Aero-Token`.
2. **3 Upload Intakes** (Desktop `local_paths`, Browser HTTP stream, Android SAF stream) all feed the exact same zero-SSD-temp RAM Ring-Buffer in `backend/internal/pipeline`.
3. **Dual VFS Isolation:** `normal_vfs.db` runs on disk (WAL); `vault_vfs.db` stays AES-256-GCM encrypted on disk/cloud (`.vdb`) and decrypts strictly into Go RAM `:memory:` SQLite while unlocked.
4. **Per-Worker MTProto Resolution:** SQLite stores permanent `(channel_id, topic_id, message_id)`; each User/Bot worker caches its own `access_hash`/`file_reference` in RAM.

## Deferred for v0.10-beta
- `backend/internal/pcsync/` (desktop `fsnotify` sync) and `android/.../SafTransferPlugin.kt` (Android SAF intake bridge) are intentionally deferred and not wired in `v0.9.0-rc10`.
