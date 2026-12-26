# FAILED_ATTEMPTS.md — Known Pitfalls & Do-Not-Retry Log

> Read before debugging. Never retry an approach listed here unless the root condition changed.

1. **`window.__TAURI__` check for Desktop downloads:** AeroDrive uses **Wails v2** (`window.go?.main?.DesktopBridge`) and **Capacitor Android** (`SafTransferPlugin`), NOT Tauri. Checking `__TAURI__` silently fell back to `res.blob()` and bloated WebView RAM. Fixed in `frontend/src/lib/download.ts`.
2. **Blindly setting `WEBKIT_DISABLE_DMABUF_RENDERER=1` on Linux:** Hurts healthy GPUs. Always use conditional risky-GPU detection / `--safe-gpu` in `packaging/linux/AppRun` and `html.linux-desktop` CSS blur guard instead.
3. **Sharing MTProto `access_hash` / `file_reference` across User and Bot sessions:** Telegram rejects cross-session references. Store permanent `(channel_id, topic_id, message_id)` in SQLite and resolve/cache per worker in RAM.
4. **Duplicate `OnApplyWindowInsetsListener` on Capacitor 8:** Overrides WebView keyboard/edge-to-edge inset propagation. Let Capacitor handle base insets cleanly.
5. **Client-side Vault password length `< 10`:** Backend (`backend/internal/crypto/password.go`) strictly enforces `>= 10` chars with U/L/Digit/Symbol. Frontend modals must mirror all 5 rules (`VaultSetupWizard.tsx`, `ChangeVaultPasswordModal.tsx`).
6. **Swallowed `tx.ExecContext` errors on `ref_count` bumps:** Silent failures corrupt deduplication reference counts. Always check, rollback, log, and report failure.
7. **Unscoped `allowMixedContent: true` on Android:** Breaks CI security checks. Keep `allowMixedContent: false` and fetch authed thumbs/media via `blob:` URLs or native `SafTransferPlugin`.
