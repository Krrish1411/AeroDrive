# CURRENT_TASK.md — Phase Handoff (`v0.9.0-rc10`)

**Next Phase:** `Phase 3` — Version Bump & Beta Release (`v0.9.0-rc10`, Android `versionCode 29`)
**Status:** `PENDING_USER_APPROVAL` (Wait for user to say **"Continue Phase 3"**)
**Base Target:** `main` after `v0.9.0-rc10` Phase 2 local commit

## Scope Summary
1. Bump version parity across all manifests to `0.9.0-rc10` and Android `versionCode 29`.
2. Run `scripts/check-version-parity.sh`, full Go & Frontend checks, and verify 300-line cap.
3. Push `main` and create annotated tag `v0.9.0-rc10` when user approves.
