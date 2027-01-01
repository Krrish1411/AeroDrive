# Security Policy

## Supported Versions

AeroDrive is currently distributed as active pre-release builds on the `0.9.0-rc*` line.

| Version | Supported |
| :--- | :--- |
| `0.9.0-rc42` (latest) | Yes |
| Earlier `0.9.0-rc*` | Upgrade to latest |

## Reporting a Vulnerability

Please report security issues privately through GitHub Security Advisories or by opening a minimal report without posting credentials, session blobs, or personal Telegram data.

- Include your AeroDrive version, OS (Linux/Windows/Android), and steps to reproduce.
- Do **not** include Telegram `api_id`, `api_hash`, bot tokens, Vault passwords, or 24-word recovery phrases.

## Security & Zero-Knowledge Architecture

- **No middleman server:** Clients connect directly from your device to Telegram via MTProto (`gotd/td`).
- **Zero hardcoded credentials:** Telegram API credentials and bot tokens are never committed to source control or GitHub Secrets; they are encrypted locally with OS-backed keys (`secrets.enc`, `0600`). Bot tokens are never synced to Telegram.
- **Vault master key derivation:** Argon2id (`t=3`, `m=64 MiB`, `p=2`, minimum `10` characters with upper/lower/digit/symbol) plus optional 24-word BIP-39 recovery derived via HKDF-SHA256.
- **Encrypted Vault storage (ADVC v2):** 64 KB internal AES-256-GCM blocks; metadata captions (`ADV1:`) and ops events (`ADOPV1:`) are encrypted with the Vault master key.
- **6-topic isolation:** Separate Telegram forum topics for `#Normal-Drive`, `#Encrypted-Vault`, `#Normal-VFS-Backups`, `#Vault-VFS-Backups`, `#Thumbnails`, and `#Vault-Thumbnails`.
- **RAM-only Vault index & zero-disk-leak policy:** `vault_vfs.vdb` is encrypted on disk/cloud and decrypted strictly into Go `:memory:` SQLite while unlocked. On lock, keys and volatile caches (thumbnails, stream chunks, ADVC headers, ObjectURLs) are wiped and Vault stream-ticket epochs are rotated immediately.
- **Localhost API protection:** Loopback-only (`127.0.0.1`) HTTP/WS server guarded by per-launch `Bearer` tokens, node-scoped HMAC stream tickets, and Argon2id rate limiting / serialization.
