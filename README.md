<div align="center">

# AeroDrive

**RAM-First Telegram Cloud Drive & Zero-Knowledge Encrypted Vault**

*Turn Telegram into a fast, private, cross-platform personal cloud drive — with zero SSD wear, native desktop & Android apps, and client-side encryption.*

[![Release](https://img.shields.io/github/v/release/krrish1411/AeroDrive?include_prereleases&style=flat-square&color=2563EB&label=Release)](https://github.com/krrish1411/AeroDrive/releases)
[![CI](https://img.shields.io/github/actions/workflow/status/krrish1411/AeroDrive/ci.yml?branch=main&style=flat-square&label=CI)](https://github.com/krrish1411/AeroDrive/actions/workflows/ci.yml)
[![Platforms](https://img.shields.io/badge/Platforms-Linux%20%7C%20Windows%20%7C%20Android-0F172A?style=flat-square)](https://github.com/krrish1411/AeroDrive/releases)
[![Go](https://img.shields.io/badge/Backend-Pure%20Go%20(CGO%3D0)-00ADD8?style=flat-square&logo=go&logoColor=white)](https://go.dev/)
[![License](https://img.shields.io/badge/License-MIT-10B981?style=flat-square)](LICENSE)

</div>

---

## Why AeroDrive?

Most cloud-drive wrappers buffer entire gigabytes onto your SSD before uploading or streaming. **AeroDrive** is engineered from the ground up to stream chunks directly through bounded RAM pipelines, keeping disk writes near zero while giving you a modern, native file-manager experience across Linux, Windows, and Android.

- **RAM-First Streaming Engine** — Pure-Go (`CGO_ENABLED=0`) backend streams uploads, downloads, and media previews in memory with bounded buffers for zero SSD wear and low RAM footprints (tested on 8 GB systems).
- **Zero-Knowledge Encrypted Vault** — Lock sensitive files inside a passphrase-protected vault encrypted client-side before chunks ever leave your device.
- **Native Cross-Platform Apps** — Lightweight native desktop windows powered by **Wails v2** (WebKitGTK on Linux, WebView2 on Windows) plus a signed **Universal Android APK** (`arm64-v8a` + `armeabi-v7a`) via Capacitor.
- **Full Telegram MTProto Auth** — Direct `gotd/td` MTProto integration supporting Phone OTP, 2FA Cloud Password, and multi-session isolation with your own Telegram `API_ID` and `API_HASH`.
- **Smart In-App Updater** — Automatically detects your OS and Linux package format (`pacman`, `apt`, `dnf`, or `AppImage`) and gives you the exact one-line update command whenever a new release ships.
- **Linux FUSE Drive Mount** — Mount your cloud folders directly into your local Linux file manager for seamless access.

---

## Architecture

```text
┌────────────────────────────────────────────────────────────────────┐
│                       AeroDrive Clients                            │
│  Linux Native (Wails/WebKitGTK) · Windows Native (Wails/WebView2)  │
│              Android Universal APK (Capacitor 8)                   │
└─────────────────────────────────┬──────────────────────────────────┘
                                  │ Localhost HTTP / WebSocket (Auth Token)
┌─────────────────────────────────▼──────────────────────────────────┐
│                  Pure-Go Engine (CGO_ENABLED=0)                    │
│  • Bounded RAM Chunk Pipeline   • Zero-Knowledge AES-GCM Vault     │
│  • Embedded SQLite Index        • Linux FUSE Virtual FS            │
│  • Auto-Update Package Detector • gotd/td MTProto Client           │
└─────────────────────────────────┬──────────────────────────────────┘
                                  │ Encrypted MTProto 2.0
┌─────────────────────────────────▼──────────────────────────────────┐
│                     Telegram Cloud Storage                         │
└────────────────────────────────────────────────────────────────────┘
```

---

## Download & Install

Grab the latest build from the **[GitHub Releases](https://github.com/krrish1411/AeroDrive/releases)** page:

### Linux

#### Arch Linux / CachyOS / EndeavourOS
```bash
# Replace <VER> with the release version (e.g. 0.9.0-rc42)
curl -LO "https://github.com/krrish1411/AeroDrive/releases/download/v<VER>/AeroDrive-<VER>-linux-amd64.pkg.tar.zst"
sudo pacman -U "./AeroDrive-<VER>-linux-amd64.pkg.tar.zst"
```

#### Debian / Ubuntu / Linux Mint
```bash
# Replace <VER> with the release version (e.g. 0.9.0-rc42)
curl -LO "https://github.com/krrish1411/AeroDrive/releases/download/v<VER>/AeroDrive-<VER>-linux-amd64.deb"
sudo apt install "./AeroDrive-<VER>-linux-amd64.deb"
```

#### Fedora / RHEL / openSUSE
```bash
# Replace <VER> with the release version (e.g. 0.9.0-rc42)
curl -LO "https://github.com/krrish1411/AeroDrive/releases/download/v<VER>/AeroDrive-<VER>-linux-amd64.rpm"
sudo dnf install "./AeroDrive-<VER>-linux-amd64.rpm"
```

#### Universal AppImage (Any Distro)
```bash
chmod +x AeroDrive-*-linux-amd64.AppImage
./AeroDrive-*-linux-amd64.AppImage
```

### Windows
- **Installer (Recommended):** Download and run `AeroDrive-*-windows-amd64-setup.exe` (NSIS installer with Start Menu & Desktop shortcuts).
- **Portable:** Download and extract `AeroDrive-*-windows-amd64-portable.zip`, then launch `aerodrive-desktop.exe`.

### Android
- Download and install the signed **Universal APK** (`AeroDrive-*-android-universal.apk`) — supports both 64-bit (`arm64-v8a`) and 32-bit (`armeabi-v7a`) Android devices.

---

## Quick Start (Telegram API Setup)

AeroDrive connects directly from your device to Telegram — there is **no middleman server**.

1. Visit [my.telegram.org](https://my.telegram.org) and sign in with your phone number.
2. Open **API development tools** and create an application to obtain your personal `API ID` and `API Hash`.
3. Launch **AeroDrive**, enter your `API ID`, `API Hash`, and phone number, then verify with your Telegram OTP (and 2FA cloud password if enabled).

> **Privacy First:** Your credentials, session keys, and vault passphrases stay strictly on your own device.

---

## Tech Stack

| Layer | Technology |
| :--- | :--- |
| **Core Engine** | Go (`CGO_ENABLED=0`), `gotd/td` MTProto, pure-Go SQLite, FUSE (Linux) |
| **Frontend UI** | React 19, TypeScript, Vite, Tailwind CSS v4, Zustand |
| **Native Desktop** | Wails v2 (WebKitGTK 4.1 on Linux, WebView2 on Windows), NSIS, `nfpm`, AppImage |
| **Mobile App** | Capacitor 8, Android SDK, Signed Universal Release APK |

---

## Building From Source

### Prerequisites
- **Go** `1.26+`
- **Node.js** `22+` and `npm`
- **Java** `21` (Android builds only)
- **Linux Desktop only:** `libgtk-3-dev`, `libwebkit2gtk-4.1-dev`, `pkg-config`

### 1. Build Frontend
```bash
cd frontend
npm ci
npm run build
```

### 2. Build Pure-Go Backend Server
```bash
cd backend
CGO_ENABLED=0 go build -ldflags="-s -w" -o ../build/aerodrive-server ./cmd/aerodrive
```

### 3. Build Native Desktop App (Linux)
```bash
mkdir -p desktop/frontend/dist
cp -r frontend/dist/* desktop/frontend/dist/
cd desktop
go mod tidy
CGO_ENABLED=1 go build -tags "desktop,production,webkit2_41" -ldflags="-s -w" -o ../build/aerodrive-desktop .
```

### 4. Run Tests
```bash
cd backend && go vet ./... && go test -race ./...
cd ../frontend && npx tsc -b --noEmit && npm run lint && npm test && npm run build
bash ../scripts/check-version-parity.sh
```

---

## Contributing & License

Issues, bug reports, and pull requests are welcome. Released under the **MIT License** — see [`LICENSE`](LICENSE) for details.
