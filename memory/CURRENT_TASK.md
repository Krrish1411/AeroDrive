# CURRENT_TASK.md — Neon -> Helium Handoff (v2)

**Task ID:** `T1.1`
**Status:** `WAITING_USER_APPROVAL`
**Assigned Worker:** Gemini Helium (Low-Tier Fast Executor)

## Objective
Bootstrap the AeroDrive monorepo skeleton (`core/` Go 1.23+ module + `ui/` React 19/TypeScript/Tailwind SPA) and implement the validated runtime configuration package (`core/config`) with exact v2 locked defaults.

## Allowed Files to Create / Edit (DO NOT touch others)
1. `core/go.mod` — Module `github.com/krrish1411/aerodrive/core`, Go 1.23+.
2. `core/config/config.go` (<= 200 lines) — `Config` struct, platform defaults (`256 MB` desktop / `64 MB` android), `Load()`, `Save()`, and `Validate()`.
3. `core/config/config_test.go` (<= 160 lines) — Table-driven unit tests covering desktop/android defaults, RAM bounds, `AutoZipThreshold` (= 20), in-place edit bounds (10–50 MB), repack % bounds, and persistence round-trip.
4. `ui/package.json`, `ui/tsconfig.json`, `ui/vite.config.ts`, `ui/tailwind.config.ts`, `ui/index.html`, `ui/src/main.tsx`, `ui/src/App.tsx` — Minimal React + TypeScript + Tailwind shell displaying `"AeroDrive"` status placeholder.

## Exact Requirements & Defaults
- `RAMCapMB`: Desktop default `256` (min `64`, max `2048`), Android default `64` (min `32`, max `512`).
- `WorkerMode`: `"single"` (default) or `"bot_pool"`.
- `SingleWorkers`: default `4` (min `1`, max `6`); `BotWorkers`: default `10` (min `1`, max `20`).
- `ChunkSizeBytes`: constant `524288` (512 KB, non-configurable).
- `SplitSizeBytes`: constant `1900 * 1024 * 1024` (~1.9 GB).
- `AutoZipFileThreshold`: constant `20` (> 20 multi-file uploads auto-zip).
- `RepackThresholdPct`: default `30` (min `5`, max `90`).
- `VFSDebounceIdleSec`: default `10`; `VFSCheckpointSec`: default `30`.
- `VaultAutoLockSec`: default `120`; `VaultLockOnTabSwitch`: default `true`.
- `MountInPlaceMaxMB`: default `25` (min `10`, max `50`); `MountInPlaceWarnEnabled`: default `true`.
- `SafeGPURenderMode`: `"auto"` (default) | `"force_disable_dmabuf"` | `"force_hardware"`.

## Verification Commands (MUST PASS 100%)
```bash
cd core && go vet ./... && go test -race -v ./config/...
cd ui && npm install && npx tsc --noEmit && npm run build
```

## Post-Completion Sync
Update `memory/STATE.md`, prepend entry to `memory/CHANGELOG.md` (max 25 entries), and end reply with `Memory synced: [...]`.
