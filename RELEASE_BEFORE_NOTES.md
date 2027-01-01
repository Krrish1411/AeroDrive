# AeroDrive — Release Before Notes (Pre-`v1.0.0` Checklist)

Mandatory items to complete **before** tagging `v1.0.0`:

- [ ] **macOS Builds & CI:** Add macOS (`arm64` + `x86_64` / `.dmg`) build & signing/packaging jobs to `.github/workflows/release.yml`.
- [ ] **Android Multi-ABI Release Builds:** Update Android release workflow to build and attach separate **`armeabi-v7a` (v7)**, **`arm64-v8a` (v8)**, and **Universal APK** artifacts.
- [ ] **Welcome & Onboarding Pages Redraft:** Redesign and polish the Welcome / Onboarding screens (first-run visual hierarchy, copy, and setup clarity).
- [ ] **Desktop Tray Icon & App Branding Polish:** Final verification of crisp tray icon + app icon across Linux, Windows, macOS, and Android.
- [ ] **Final Exhaustive End-to-End QA Pass:** Once `v0.9.0-rc42` passes 100%, run one complete angle-by-angle full-app QA Test Pad covering every feature across PC + Android before tagging `v1.0.0`.
- [ ] **Launch Assets:** Finalize product video ad and README showcase before public `v1.0.0` release.
