# CURRENT_TASK.md — Phase Handoff (`v0.9.0-rc10`)

**Next Phase:** `Phase 2` — Wire `BotPoolSection` + Android `VaultBiometric` + WS `transfer.dir_summary`
**Status:** `PENDING_USER_APPROVAL` (Wait for user to say **"Continue Phase 2"**)
**Base Target:** `main` after `v0.9.0-rc10` Phase 1 local commit

## Scope Summary (Actual `backend/` + `frontend/` Paths)
1. Wire `BotPoolSection` into the Settings view under `frontend/src/features/settings/` backed by `backend/internal/api/`.
2. Wire Android `VaultBiometricPlugin.kt` (`android/app/src/main/java/.../aerodrive/VaultBiometricPlugin.kt`) with Vault unlock flow in `frontend/src/features/vault/` (`BIOMETRIC_STRONG` only, negative button `Password`).
3. Emit and consume WS `transfer.dir_summary` across `backend/internal/api/routes_transfers_dir_zip.go` (or dir transfer routes) and `frontend/src/lib/ws.ts` / `frontend/src/stores/useTransferStore.ts`.

## Guardrails
- Keep every `.go`, `.ts`, `.tsx`, and `.kt` file strictly `<= 300` lines (target `<= 250`).
- Read `memory/CONTRACTS.md` before any API/WS contract change.
- Stay in beta (`v0.9.0-rc10`, do NOT bump version until Phase 3).
- Verify Go (`go vet ./... && go test -race ./...`) and Frontend (`npx tsc -b --noEmit && npx eslint src --max-warnings 0 && npm test && npm run build`).
