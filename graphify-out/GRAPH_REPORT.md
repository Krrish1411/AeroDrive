# Graph Report - AeroDrive  (2026-12-22)

## Corpus Check
- 213 files · ~105,103 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 24 file(s) not represented in the graph (top: .xml 13, (none) 4, .properties 2)

## Summary
- 1757 nodes · 5611 edges · 99 communities (80 shown, 19 thin omitted)
- Extraction: 84% EXTRACTED · 16% INFERRED · 0% AMBIGUOUS · INFERRED: 893 edges (avg confidence: 0.85)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `88c52af5`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- aerodrive/main.go
- Server
- Manager
- ci.yml
- EngineProcess
- testing.T
- .Read
- FEATURES_DONE.md — AeroDrive Verified Completed Features
- GotdAuthBackend
- repackEntryItem
- react
- SafTransferPlugin.kt
- FEATURES_DONE.md — AeroDrive Verified Completed Features
- App.tsx
- api.ts
- apiRequest
- run
- useUiStore
- VaultBiometricPlugin
- RunResumableDownload
- WorkerPool
- react
- FolderWatcher
- WorkerRefCache
- FEATURES_DONE.md — AeroDrive Verified Completed Features
- AeroDrive
- AeroDriveService
- GotdBlobStore
- ChannelManager
- AeroDrive — Aasan Bhasha Mein Poora Deep-Dive Blueprint (Non-Coder Guide v2)
- cleanup-runs.yml
- delta_log.go
- compilerOptions
- nfpm.yaml
- AuthManager
- context.Context
- dependencies
- CreateVaultHeader
- IdleFreeingLRUCache
- BLUEPRINT.md
- release.yml
- CloudSync
- wails.json
- EngineBridgePlugin
- XVI. FRONTEND SPA ARCHITECTURE (REACT 19 + TS + TAILWIND, 10K+ VIRTUALIZED GRID, RICH PLAYER, OFFLINE MODE)
- androidBridge.ts
- ExampleInstrumentedTest.java
- VaultKeyHolder
- ThumbCache
- env
- 2. Core REST API Endpoints
- eslint.config.js
- HoldToConfirmButton
- steps
- with
- AGENTS.md — AeroDrive AI Engineering Protocol (v2)
- memzero
- XI. VIRTUAL OVERLAY EDITS & ZERO-SSD-WEAR DEAD-BYTE ARCHIVE REPACKING
- @types/qrcode@^1.5.5
- PackBuilder
- IV. TELEGRAM MTPROTO ENGINE, MULTI-BOT POOL, PER-WORKER REFERENCE CACHE & RATE-LIMIT DEFENSE
- package.json
- AppModals.tsx
- version
- formatBytes
- VI. LIVE-STREAMED SEEKABLE `.zip` PACKAGING, `> 20` AUTO-ZIP RULE & 1.9 GB VOLUME SPLITTING
- vite.config.ts
- DO_NOT_BREAK.md — AeroDrive Hard Invariants (Max 60 Lines)
- TestFFmpegProbeNeverPanics
- II. GLOBAL SYSTEM TOPOLOGY, PROCESS LIFECYCLE & SECURITY PERIMETER
- VII. ZERO-KNOWLEDGE ENCRYPTED VAULT: KEY HIERARCHY, `.vault` BINARY FORMAT & RAM `:memory:` DB
- snapshotPayload
- MainActivity.java
- X. CRASH-PROOF DEBOUNCED DELTA + SNAPSHOT CLOUD SYNC & MULTI-DEVICE CONFLICT DIFF ENGINE
- XVII. ANDROID 14/15/16 ARCHITECTURE (CAPACITOR, `libaerodrive.so`, `dataSync` SERVICE, `BIOMETRIC_STRONG`)
- 18.2 GitHub Actions CI/CD Workflows (Zero Local Builds)
- III. USER-OWNED CREDENTIALS, ENCRYPTED LOCAL VAULT STORAGE & QR/OTP AUTH
- V. BOUNDED RAM-FIRST ADAPTIVE RING-BUFFER PIPELINE (3 UPLOAD INTAKES, DOWNLOAD RESUME & VLC PREFETCH)
- scripts
- PROJECT_MAP.md — AeroDrive (Max 80 Lines)
- XII. LOCAL-ONLY BOT TOKEN & CONFIG PORTABILITY (QR CODE & ENCRYPTED `.aeroconfig`)
- XIII. HYBRID SMART DESKTOP DRIVE MOUNT (PURE-GO LINUX `go-fuse/v2` & DYNAMIC WINDOWS WINFSP)
- I. SYSTEM PHILOSOPHY, PRODUCT SCOPE & NON-NEGOTIABLE ENGINEERING LAWS
- IX. DUAL SQLITE VFS ARCHITECTURE, FAST `VACUUM`+ZSTD COMPRESSION, INDIVIDUAL BLAKE3 DEDUP & 30-DAY TRASH
- @capacitor/cli
- build-android
- build-windows
- DECISIONS.md
- github.com/krrish1411/aerodrive/backend
- github.com/krrish1411/aerodrive/desktop

## God Nodes (most connected - your core abstractions)
1. `Server` - 86 edges
2. `NewServer()` - 65 edges
3. `writeError()` - 49 edges
4. `writeJSON()` - 49 edges
5. `apiRequest()` - 44 edges
6. `react` - 38 edges
7. `lucide-react` - 36 edges
8. `Manager` - 34 edges
9. `useUiStore` - 32 edges
10. `run()` - 29 edges

## Surprising Connections (you probably didn't know these)
- `Mode B: Hybrid Bot Pool (`worker_mode = "bot_pool"`)` --references--> `WorkerPool`  [INFERRED]
  BLUEPRINT.md → backend/internal/tg/worker_pool.go
- `CHANGELOG.md — AeroDrive Rolling Log (Keep Last 25 Entries)` --references--> `GotdBlobStore`  [INFERRED]
  memory/CHANGELOG.md → backend/internal/tg/gotd_blobs.go
- `Exact Next 3 Tasks` --references--> `GotdBlobStore`  [INFERRED]
  memory/STATE.md → backend/internal/tg/gotd_blobs.go
- `FEATURES_DONE.md — AeroDrive Verified Completed Features` --references--> `ListNodes()`  [INFERRED]
  memory/FEATURES_DONE.md → backend/internal/vfs/repo_nodes.go
- `FEATURES_DONE.md — AeroDrive Verified Completed Features` --references--> `CreateFolder()`  [INFERRED]
  memory/FEATURES_DONE.md → backend/internal/vfs/repo_nodes.go

## Import Cycles
- None detected.

## Communities (99 total, 19 thin omitted)

### Community 0 - "aerodrive/main.go"
Cohesion: 0.08
Nodes (19): ghRelease, ghReleaseAsset, UpdateCheckResponse, WSEvent, comparePrerelease(), compareSemver(), parseSemver(), TestCompareSemver() (+11 more)

### Community 1 - "Server"
Cohesion: 0.08
Nodes (27): errorBody, errorEnvelope, Server, wsClient, WSHub, allowsQueryToken(), AuthMiddleware(), extractBearerToken() (+19 more)

### Community 2 - "Manager"
Cohesion: 0.12
Nodes (12): Deps, NewManager(), NewManager(), TestAdapterInPlaceEditCapAndEveryTimeWarning(), NewManager(), NewAdapter(), BlobRangeFetcher, Adapter (+4 more)

### Community 3 - "ci.yml"
Cohesion: 0.06
Nodes (39): defaults, name, runs-on, steps, concurrency, cancel-in-progress, group, run (+31 more)

### Community 4 - "EngineProcess"
Cohesion: 0.17
Nodes (10): locateServerBinary(), startEngineProcess(), EngineProcess, EngineReady, main(), run(), configureProcAttrs(), stopProc() (+2 more)

### Community 5 - "testing.T"
Cohesion: 0.16
Nodes (32): GenerateLaunchToken(), TestOfflineReadOnlyGuard(), TestStaticUIServingAndAuthBoundary(), TestHandleUpdateCheckWithMockGitHub(), TestQRStartSurvivesRequestContextAndCancelsOnShutdown(), setupTestServer(), TestConfigAndNodeCRUDCycle(), TestHealthAuthAndVaultLocked() (+24 more)

### Community 6 - ".Read"
Cohesion: 0.21
Nodes (4): stableIno(), fuseDirNode, fuseFileNode, fuseRootNode

### Community 7 - "FEATURES_DONE.md — AeroDrive Verified Completed Features"
Cohesion: 0.12
Nodes (22): NewStore(), TestStoreCorruptPreservesFile(), TestStoreMissingReturnsErrNotFound(), TestStoreSealUnsealRoundTripAndNoPlaintext(), TestEncryptedSessionStorageUserAndBotIsolation(), MinimalBotAdminRights(), NewBotManager(), NewGotdAuthBackend() (+14 more)

### Community 8 - "GotdAuthBackend"
Cohesion: 0.13
Nodes (10): fakeQRAuthBackend, friendlyMTProtoAuthError(), isAuthRestartError(), maskPhone(), TestIs2FANeededDetectsGotdErrPasswordAuthNeeded(), is2FANeeded(), AuthUser, fakeAuthBackend (+2 more)

### Community 9 - "repackEntryItem"
Cohesion: 0.10
Nodes (6): NewLocalFileItem(), LocalFileItem, memUploadItem, repackEntryItem, StreamUploadItem, UploadItem

### Community 10 - "react"
Cohesion: 0.11
Nodes (25): AeroSelect(), AeroSelectOption, AeroSelectProps, AeroSlider(), AeroSliderProps, AeroToggle(), AeroToggleProps, MountStatusDTO (+17 more)

### Community 12 - "FEATURES_DONE.md — AeroDrive Verified Completed Features"
Cohesion: 0.11
Nodes (21): DecryptRange(), deriveFileKey(), EncodeADVCHeader(), EncryptedSize(), makeBlockAAD(), makeBlockNonce(), NewADVCEncryptReader(), ParseADVCHeader() (+13 more)

### Community 13 - "App.tsx"
Cohesion: 0.12
Nodes (24): App(), handleConfirmUpload(), LoginScreen, SettingsView, TrashAndRepackView, VaultUnlockGate(), handleUnlock(), triggerShake() (+16 more)

### Community 14 - "api.ts"
Cohesion: 0.13
Nodes (17): ApiGuideModalProps, StepOneApiSetupProps, TwoFactorModalProps, SPEEDS, QrConfigTransferModal(), handleImportFile(), QrConfigTransferModalProps, VaultSetupWizard() (+9 more)

### Community 15 - "apiRequest"
Cohesion: 0.09
Nodes (34): submitCreateFolder(), ApiGuideModal(), handleSubmit(), LoginScreen(), handlePhoneSubmit(), LoginScreenProps, LoginTab, PhoneStep (+26 more)

### Community 17 - "run"
Cohesion: 0.13
Nodes (18): detectUIDir(), main(), run(), newCloudSyncWire(), Load(), Save(), TestLoadCorruptJSONReturnsError(), TestSanitizeClampsBounds() (+10 more)

### Community 18 - "useUiStore"
Cohesion: 0.12
Nodes (27): FileCard(), FileCardProps, NodeIcon(), computeColumns(), VirtualFileGrid(), ConflictDiffModalProps, TABS, MOBILE_CATS (+19 more)

### Community 19 - "VaultBiometricPlugin"
Cohesion: 0.14
Nodes (3): VaultBiometricPlugin, AuthenticationCallback, AuthenticationCallback

### Community 20 - "RunResumableDownload"
Cohesion: 0.18
Nodes (13): RunResumableDownload(), TestResumableDownloadDropAndResumeAt50Pct(), NewRAMBudgetPool(), NewRAMBudgetPoolWithSlots(), TestRAMPoolBudgetBackpressureAndSensitiveZeroing(), TestRAMPoolReorderRingOutOfOrderSequentialFlush(), TestReorderRingCancelUnblocksPushAndDrain(), NewReorderRing() (+5 more)

### Community 21 - "WorkerPool"
Cohesion: 0.17
Nodes (10): NewWorkerLimiter(), TestRateLimitFloodWaitAndPremiumWait(), NewWorkerPool(), selectLeastInFlight(), TestWorkerPoolGracefulDrainRemove(), TestWorkerPoolRoutingFloodSkipAndFallback(), TransferMode, Worker (+2 more)

### Community 22 - "react"
Cohesion: 0.16
Nodes (14): ImageLightbox(), ImageLightboxProps, MediaPlayerModal(), MediaPlayerModalProps, PdfViewer(), PdfViewerProps, VideoPlayer(), loadSubtitle() (+6 more)

### Community 23 - "FolderWatcher"
Cohesion: 0.35
Nodes (4): ShouldIgnorePath(), NewFolderWatcher(), FolderWatcher, SyncFolder

### Community 24 - "WorkerRefCache"
Cohesion: 0.07
Nodes (28): countingReader, cloneLocation(), isFileReferenceError(), NewWorkerRefCache(), TestWorkerRefCacheFileReferenceExpiredSelfHealing(), TestWorkerRefCacheSingleflightCoalescingAndIsolation(), 20.1 Mandatory Automated Test Suites, 20.2 Target Performance Benchmarks (v1 Release Gate) (+20 more)

### Community 25 - "FEATURES_DONE.md — AeroDrive Verified Completed Features"
Cohesion: 0.11
Nodes (29): ListRepackCandidates(), TestRepackVolumeReclaimsDeadSpace(), CompressSnapshot(), readSnapshot(), CreateFolder(), GetNode(), ListNodes(), RenameOrMoveNode() (+21 more)

### Community 26 - "AeroDrive"
Cohesion: 0.10
Nodes (20): 1. Build Frontend, 2. Build Pure-Go Backend Server, 3. Build Native Desktop App (Linux), 4. Run Tests, AeroDrive, Android, Arch Linux / CachyOS / EndeavourOS, Architecture (+12 more)

### Community 28 - "GotdBlobStore"
Cohesion: 0.15
Nodes (12): ComputeBLAKE3Stream(), parseBlobRef(), TestGotdBlobStoreValidationAndUnconfiguredSession(), TestParseBlobRef(), randomInt64(), resolveChannelInputPeer(), fitWithinMaxEdge(), GenerateThumbnailRAM() (+4 more)

### Community 29 - "ChannelManager"
Cohesion: 0.14
Nodes (10): extractCreatedChannel(), findChannelByID(), extractSentMsgID(), resolveInputChannel(), resolveMessageDocument(), ChannelManager, SQLMetaStore, StorageChannelsResponse (+2 more)

### Community 30 - "AeroDrive — Aasan Bhasha Mein Poora Deep-Dive Blueprint (Non-Coder Guide v2)"
Cohesion: 0.11
Nodes (18): 10. Rich Media Player, VLC Fallback & Offline Read-Only Mode, 11. Safe Delete (30-Day Trash), Individual Dedup, Sync & Desktop Mount, 12. AI (Gemini Neon + Helium) Se Low Tokens Mein App Banwane Ka Exact Tareeka, 1. AeroDrive Asal Mein Kya Hai? (Big Picture), 2.1 Developer Ki Keys Share Kyun Nahi Karni?, 2. Login, `api_id` / `api_hash` Security Aur Privacy Guarantee, 3. Telegram Ke Andar Data Kaise Organized Rahega?, 4. Dual Database Secret (Vault Ke File Names Bhi 100% Secret!) (+10 more)

### Community 31 - "cleanup-runs.yml"
Cohesion: 0.11
Nodes (18): GH_TOKEN, REPO, jobs, prune-runs, name, on, schedule, workflow_dispatch (+10 more)

### Community 32 - "delta_log.go"
Cohesion: 0.36
Nodes (9): EncodeDeltasZstd(), AppendDelta(), FormatSyncCaption(), ListPendingDeltas(), MarkDeltasUploaded(), ParseSyncCaption(), TestDeltaLogCaptionAndZstdEncoding(), DeltaEntry (+1 more)

### Community 33 - "compilerOptions"
Cohesion: 0.12
Nodes (16): compilerOptions, allowImportingTsExtensions, isolatedModules, jsx, lib, module, moduleDetection, moduleResolution (+8 more)

### Community 34 - "nfpm.yaml"
Cohesion: 0.12
Nodes (16): arch, contents, dst, file_info, src, type, description, mode (+8 more)

### Community 35 - "AuthManager"
Cohesion: 0.16
Nodes (15): NewAuthManager(), maskAPIHash(), normalizePhone(), TestAuthFlowPhoneOTP2FAAndLogout(), TestAuthFlowWrapped2FAError(), TestQRLogin2FARequiredTransitionsToAwaiting2FA(), TestQRLoginStartAndCancel(), TestUnverifiedSessionBlobNotLoggedIn() (+7 more)

### Community 36 - "context.Context"
Cohesion: 0.10
Nodes (17): recordingBlobFetcher, CheckAndLinkIndividualDedup(), EnsureStorageGroup(), loadTopologyFromMeta(), wrapBootstrapErr(), WithUploadMeta(), TestRateLimitCommitQueueSpacingAndCancel(), DecompressSnapshot() (+9 more)

### Community 37 - "dependencies"
Cohesion: 0.12
Nodes (16): dependencies, @capacitor/android@^8.7.1, @fontsource/inter@^5.2.5, @fontsource/jetbrains-mono@^5.2.5, lucide-react@^0.487.0, pdfjs-dist@^5.1.91, qrcode@^1.5.4, react@^19.1.0 (+8 more)

### Community 38 - "CreateVaultHeader"
Cohesion: 0.25
Nodes (15): writeVaultHeaderAtomic(), DeriveSeedKEK(), GenerateMnemonic24(), ValidateMnemonic24(), TestValidatePasswordRules(), TestVaultHeaderBIP39AndPasswordChange(), DerivePasswordKEK(), ValidatePassword() (+7 more)

### Community 39 - "IdleFreeingLRUCache"
Cohesion: 0.23
Nodes (6): NewIdleFreeingLRUCache(), TestIdleFreeingLRUCacheEvictsToZeroMB(), NewCommitQueue(), parseFloodWait(), IdleFreeingLRUCache, CommitQueue

### Community 40 - "BLUEPRINT.md"
Cohesion: 0.17
Nodes (11): 14.1 Desktop Folder Watcher (`core/pcsync/watcher.go`), 14.2 Android Folder Auto-Sync (`SAFBridge` + `WorkManager`), 15.1 Zero-Copy VLC & Built-In Media Range Streamer (`core/api/stream.go`), 15.2 Complete API Error Code Reference, 8.1 Zero-Bloat Generation Matrix (No 80 MB Bundled `ffmpeg`!), 8.2 Cloud Thumbnail Pack Format (`.atp` & `.vatp`), BLUEPRINT.md — AeroDrive Exhaustive Technical Architecture & Engineering Bible (v2.0), MASTER TABLE OF CONTENTS (+3 more)

### Community 41 - "release.yml"
Cohesion: 0.13
Nodes (14): name, runs-on, concurrency, cancel-in-progress, group, jobs, build-linux, publish-release (+6 more)

### Community 42 - "CloudSync"
Cohesion: 0.26
Nodes (6): NewCloudSync(), ReconcileDeltas(), ValidateResolution(), TestReconcileAutoMergeAndConflictResolution(), CloudSync, Conflict

### Community 43 - "wails.json"
Cohesion: 0.14
Nodes (13): author, name, frontend:build, frontend:dev:serverUrl, frontend:dir, frontend:install, info, comments (+5 more)

### Community 45 - "XVI. FRONTEND SPA ARCHITECTURE (REACT 19 + TS + TAILWIND, 10K+ VIRTUALIZED GRID, RICH PLAYER, OFFLINE MODE)"
Cohesion: 0.40
Nodes (5): 16.1 State Management & Render-Storm Prevention, 16.2 10,000+ Files 60 FPS Virtualization Architecture, 16.3 Feature-Rich Built-In Media Player (`ui/src/features/media/`), 16.4 Offline Read-Only Mode (`ui/src/components/OfflineBanner.tsx`), XVI. FRONTEND SPA ARCHITECTURE (REACT 19 + TS + TAILWIND, 10K+ VIRTUALIZED GRID, RICH PLAYER, OFFLINE MODE)

### Community 46 - "androidBridge.ts"
Cohesion: 0.20
Nodes (8): @capacitor/core@^8.7.1, connectAndroidEngine(), delay(), EngineBridge, EngineBridgePlugin, EngineEndpoint, configureApi(), @capacitor/core

### Community 48 - "VaultKeyHolder"
Cohesion: 0.33
Nodes (3): TestVaultKeyHolderAutoLock(), NewVaultKeyHolder(), VaultKeyHolder

### Community 49 - "ThumbCache"
Cohesion: 0.14
Nodes (11): NewThumbCache(), safeFileName(), TestThumbCacheHydratesDiskLRUOnRestartAndHardensFilename(), TestThumbCacheNormalDiskAndVaultRAMWipe(), initApiFromRuntime(), woff2Only(), CHANGELOG.md — AeroDrive Rolling Log (Keep Last 25 Entries), Exact Next 3 Tasks (+3 more)

### Community 50 - "env"
Cohesion: 0.17
Nodes (12): AERODRIVE_VERSION, ANDROID_KEY_ALIAS, ANDROID_KEY_PASSWORD, ANDROID_KEYSTORE_BASE64, ANDROID_KEYSTORE_PASSWORD, ANDROID_KEYSTORE_PATH, APPIMAGE_EXTRACT_AND_RUN, GH_TOKEN (+4 more)

### Community 51 - "2. Core REST API Endpoints"
Cohesion: 0.17
Nodes (11): 1. Local Server, Auth & Security Contract, 2.1 Auth, Credentials, QR Login & Local Config Transfer, 2.2 VFS Browser, Categories, Playback State & Offline Search, 2.3 Transfers (3 Zero-SSD Upload Intakes, Resume Downloads, Stream & Repack), 2.4 Vault Security, 2.5 VFS Sync, PC Sync, Desktop Mount & Settings, 2. Core REST API Endpoints, 3. Shared DTO Shapes (+3 more)

### Community 52 - "eslint.config.js"
Cohesion: 0.19
Nodes (13): devDependencies, eslint@^9.24.0, @eslint/js@^9.24.0, eslint-plugin-react-hooks@^5.2.0, eslint-plugin-react-refresh@^0.4.19, globals@^16.0.0, typescript-eslint@^8.30.1, eslint (+5 more)

### Community 54 - "steps"
Cohesion: 0.40
Nodes (11): steps, steps, steps, steps, id, if, name, run (+3 more)

### Community 55 - "with"
Cohesion: 0.18
Nodes (11): with, cache, cache-dependency-path, distribution, go-version-file, if-no-files-found, java-version, merge-multiple (+3 more)

### Community 56 - "AGENTS.md — AeroDrive AI Engineering Protocol (v2)"
Cohesion: 0.20
Nodes (9): 1. MANDATORY PRE-TASK READ ORDER (BEFORE ANY TASK), 1A. GRAPH-FIRST, LOW-TOKEN WORKFLOW (GRAPHIFY), 2. ROLE SPLIT (NEON PLANNER vs HELIUM WORKER), 3. BEFORE EDITING CODE (MANDATORY PRE-FLIGHT), 4. STRICT CODE HYGIENE & TOKEN-SAVING LAWS, 5. AUTOMATIC POST-UPDATE MEMORY SYNC (WITHOUT BEING ASKED), 6. MANDATORY RESPONSE FOOTER, 7. FIRST-TIME BOOTSTRAP RULE (+1 more)

### Community 57 - "memzero"
Cohesion: 0.12
Nodes (16): ExportAeroConfig(), ImportAeroConfig(), deriveMachineKey(), SetAndroidWrappingKey(), deriveMachineKey(), loadOrCreateSalt(), readLinuxMachineID(), deriveMachineKey() (+8 more)

### Community 58 - "XI. VIRTUAL OVERLAY EDITS & ZERO-SSD-WEAR DEAD-BYTE ARCHIVE REPACKING"
Cohesion: 0.67
Nodes (3): 11.1 Zero-Bandwidth Virtual Overlay Operations, 11.2 User-Configurable Dead-Byte Repack Engine (`core/archive/repack.go`), XI. VIRTUAL OVERLAY EDITS & ZERO-SSD-WEAR DEAD-BYTE ARCHIVE REPACKING

### Community 60 - "PackBuilder"
Cohesion: 0.40
Nodes (7): BuildPack(), ExtractFromPack(), NewPackBuilder(), TestPackBuilderAndEncryptedVATP(), BuiltPack, PackBuilder, ThumbItem

### Community 63 - "IV. TELEGRAM MTPROTO ENGINE, MULTI-BOT POOL, PER-WORKER REFERENCE CACHE & RATE-LIMIT DEFENSE"
Cohesion: 0.22
Nodes (9): 4.1 Official Telegram MTProto Specifications (Hard Rules), 4.2 Dual Worker Pool Design (Single Account vs Hybrid Bot Pool), 4.3 Per-Worker MTProto Reference Cache (The Multi-Bot Bug Fix), 4.4 Global Adaptive `FLOOD_WAIT` Coordinator & `sendMedia` FIFO Queue, IV. TELEGRAM MTPROTO ENGINE, MULTI-BOT POOL, PER-WORKER REFERENCE CACHE & RATE-LIMIT DEFENSE, Mode A: Single User Account (`worker_mode = "single"`), Mode B: Hybrid Bot Pool (`worker_mode = "bot_pool"`), Resolution & Auto-Refresh Flow (+1 more)

### Community 64 - "package.json"
Cohesion: 0.15
Nodes (12): tailwindcss@^4.1.4, @types/react@^19.1.0, @types/react-dom@^19.1.0, typescript@^5.8.3, name, private, type, version (+4 more)

### Community 65 - "AppModals.tsx"
Cohesion: 0.08
Nodes (24): NewFolderModal(), NewFolderModalProps, UploadDecisionModal(), UploadDecisionModalProps, StorageChannelModal(), StorageChannelModalProps, StorageChannelsResponse, StorageChannelSummary (+16 more)

### Community 66 - "version"
Cohesion: 0.22
Nodes (9): version, on, push, workflow_dispatch, tags, default, description, required (+1 more)

### Community 67 - "formatBytes"
Cohesion: 0.21
Nodes (10): TransferDrawer(), TransferDrawerProps, TransferRow(), TransferRowProps, TopCommandBar(), TopCommandBarProps, formatBytes(), TransferJobDTO (+2 more)

### Community 68 - "VI. LIVE-STREAMED SEEKABLE `.zip` PACKAGING, `> 20` AUTO-ZIP RULE & 1.9 GB VOLUME SPLITTING"
Cohesion: 0.29
Nodes (5): 6.1 Upload Packaging Decision Matrix (Enforced in BOTH UI & Go Backend), 6.2 Hybrid Compression Map Inside `.zip` (`core/archive/compression.go`), 6.3 Exact Live-Streaming 1.9 GB `.zip` Volume Splitter (`core/archive/stream_zip.go`), VI. LIVE-STREAMED SEEKABLE `.zip` PACKAGING, `> 20` AUTO-ZIP RULE & 1.9 GB VOLUME SPLITTING, countingWriter

### Community 69 - "vite.config.ts"
Cohesion: 0.29
Nodes (6): @tailwindcss/vite@^4.1.4, vite@^6.3.2, @vitejs/plugin-react@^4.4.1, @tailwindcss/vite, vite, @vitejs/plugin-react

### Community 70 - "DO_NOT_BREAK.md — AeroDrive Hard Invariants (Max 60 Lines)"
Cohesion: 0.29
Nodes (6): 1. Zero-SSD-Wear, RAM Caps & Resume, 2. Telegram API, Multi-Bot & Credential Safety, 3. Vault Isolation & Zero-Leakage, 4. VFS Compression, Dedup & Trash, 5. Platform, Mount & Code Caps, DO_NOT_BREAK.md — AeroDrive Hard Invariants (Max 60 Lines)

### Community 71 - "TestFFmpegProbeNeverPanics"
Cohesion: 0.53
Nodes (3): NewFFmpegThumbProbe(), TestFFmpegProbeNeverPanics(), FFmpegThumbProbe

### Community 73 - "II. GLOBAL SYSTEM TOPOLOGY, PROCESS LIFECYCLE & SECURITY PERIMETER"
Cohesion: 0.33
Nodes (6): 2.1 End-to-End Component Diagram, 2.2 Process Startup, Single-Instance Lock & Shutdown Sequence, 2.3 Security Perimeter & Loopback Hardening, Graceful Shutdown Sequence (Crash-Resilient), II. GLOBAL SYSTEM TOPOLOGY, PROCESS LIFECYCLE & SECURITY PERIMETER, Startup Sequence (Deterministic, < 300 ms Cold Boot)

### Community 74 - "VII. ZERO-KNOWLEDGE ENCRYPTED VAULT: KEY HIERARCHY, `.vault` BINARY FORMAT & RAM `:memory:` DB"
Cohesion: 0.33
Nodes (6): 7.1 Dual VFS Isolation Architecture (Zero Metadata Leakage), 7.2 Master Key Hierarchy & Recovery (`core/vault/keystore.go`), 7.3 Single-File `.vault` Binary Format (ADVC v2 — 64 KB Seekable Blocks), 7.4 Vault Auto-Lock & RAM Zeroization, Exact O(1) Random-Access Seek Formula (For VLC & Single-File `.zip` Extraction), VII. ZERO-KNOWLEDGE ENCRYPTED VAULT: KEY HIERARCHY, `.vault` BINARY FORMAT & RAM `:memory:` DB

### Community 75 - "snapshotPayload"
Cohesion: 0.40
Nodes (4): blobRow, metaRow, nodeRow, snapshotPayload

### Community 77 - "X. CRASH-PROOF DEBOUNCED DELTA + SNAPSHOT CLOUD SYNC & MULTI-DEVICE CONFLICT DIFF ENGINE"
Cohesion: 0.40
Nodes (5): 10.1 Why Dual-Stream Debounced Sync Is Mandatory, 10.2 Exact Sync State Machine (`core/syncer/engine.go`), 10.3 Startup Reconciliation & Multi-Device Conflict Resolution Algorithm, 3-Way Node-Level Merge Algorithm, X. CRASH-PROOF DEBOUNCED DELTA + SNAPSHOT CLOUD SYNC & MULTI-DEVICE CONFLICT DIFF ENGINE

### Community 78 - "XVII. ANDROID 14/15/16 ARCHITECTURE (CAPACITOR, `libaerodrive.so`, `dataSync` SERVICE, `BIOMETRIC_STRONG`)"
Cohesion: 0.40
Nodes (5): 17.1 Go Core Packaging on Android (100% W^X & Play/Android 14+ Compliant), 17.2 Android 14/15/16 Foreground Service (`GoEngineService.kt`), 17.3 Strict `BIOMETRIC_STRONG` Vault Plugin (`VaultBiometricPlugin.kt`), 17.4 Android 15/16 Edge-to-Edge Notch, Keyboard & R8 Safety, XVII. ANDROID 14/15/16 ARCHITECTURE (CAPACITOR, `libaerodrive.so`, `dataSync` SERVICE, `BIOMETRIC_STRONG`)

### Community 79 - "18.2 GitHub Actions CI/CD Workflows (Zero Local Builds)"
Cohesion: 0.40
Nodes (5): 18.1 Smart Conditional Linux AppImage GPU Guard (Zero Blind Hardware Disable!), 18.2 GitHub Actions CI/CD Workflows (Zero Local Builds), Workflow 1: `.github/workflows/ci.yml` (Every Push & PR), Workflow 2: `.github/workflows/release.yml` (On Git Tag `v*.*.*`), XVIII. LINUX PACKAGING, SMART CONDITIONAL APPIMAGE GPU GUARD & GITHUB ACTIONS CI/CD MATRIX

### Community 80 - "III. USER-OWNED CREDENTIALS, ENCRYPTED LOCAL VAULT STORAGE & QR/OTP AUTH"
Cohesion: 0.40
Nodes (5): 3.1 Zero Developer Keys Policy (Why No GitHub Secrets for Telegram API), 3.2 OS-Native Encrypted Credential Storage (`core/config/credstore.go`), 3.3 Dual Login Flows (Phone+OTP+2FA & Desktop/Browser QR Login), 3.4 Automatic Supergroup & 4-Topic Bootstrap (`core/telegram/bootstrap.go`), III. USER-OWNED CREDENTIALS, ENCRYPTED LOCAL VAULT STORAGE & QR/OTP AUTH

### Community 81 - "V. BOUNDED RAM-FIRST ADAPTIVE RING-BUFFER PIPELINE (3 UPLOAD INTAKES, DOWNLOAD RESUME & VLC PREFETCH)"
Cohesion: 0.40
Nodes (5): 5.1 Mathematical Memory Budget & Backpressure Engine, 5.2 Three Unified Zero-SSD Upload Intakes (Desktop, Browser, Android Fix), 5.3 Upload Producer-Consumer Pipeline (`n..n+32` Lookahead), 5.4 Download Pipeline & Interrupted Download Resume (Zero Temp Files!), V. BOUNDED RAM-FIRST ADAPTIVE RING-BUFFER PIPELINE (3 UPLOAD INTAKES, DOWNLOAD RESUME & VLC PREFETCH)

### Community 82 - "scripts"
Cohesion: 0.40
Nodes (5): scripts, build, dev, lint, preview

### Community 83 - "PROJECT_MAP.md — AeroDrive (Max 80 Lines)"
Cohesion: 0.40
Nodes (4): Folder Structure (`backend/` + `frontend/` canonical), How Parts Connect, PROJECT_MAP.md — AeroDrive (Max 80 Lines), Tech Stack

### Community 85 - "XII. LOCAL-ONLY BOT TOKEN & CONFIG PORTABILITY (QR CODE & ENCRYPTED `.aeroconfig`)"
Cohesion: 0.50
Nodes (4): 12.1 Strict Zero-Cloud-Sync Policy for Bot Tokens, 12.2 Cross-Device Transfer: Local QR Code & Password-Protected `.aeroconfig`, Encrypted Payload Format (`.aeroconfig` / QR Payload), XII. LOCAL-ONLY BOT TOKEN & CONFIG PORTABILITY (QR CODE & ENCRYPTED `.aeroconfig`)

### Community 86 - "XIII. HYBRID SMART DESKTOP DRIVE MOUNT (PURE-GO LINUX `go-fuse/v2` & DYNAMIC WINDOWS WINFSP)"
Cohesion: 0.50
Nodes (4): 13.1 Platform Driver Strategy (Zero Linux CGO!), 13.2 Zero-Idle RAM LRU Cache (`core/mount/lru.go`), 13.3 Complete FUSE/WinFsp Operations Matrix, XIII. HYBRID SMART DESKTOP DRIVE MOUNT (PURE-GO LINUX `go-fuse/v2` & DYNAMIC WINDOWS WINFSP)

### Community 87 - "I. SYSTEM PHILOSOPHY, PRODUCT SCOPE & NON-NEGOTIABLE ENGINEERING LAWS"
Cohesion: 0.50
Nodes (4): 1.1 The Core Problem AeroDrive Solves, 1.2 The 15 Hard Engineering Laws (Invariants), 1.3 Complete v1 Platform Distribution Matrix, I. SYSTEM PHILOSOPHY, PRODUCT SCOPE & NON-NEGOTIABLE ENGINEERING LAWS

### Community 88 - "IX. DUAL SQLITE VFS ARCHITECTURE, FAST `VACUUM`+ZSTD COMPRESSION, INDIVIDUAL BLAKE3 DEDUP & 30-DAY TRASH"
Cohesion: 0.50
Nodes (4): 9.1 Fast Maximum DB Compression (`VACUUM` + Pure-Go Zstd), 9.2 Strict Individual-File-Only BLAKE3 Deduplication, 9.3 30-Day Trash & Safe `ref_count` Lifecycle, IX. DUAL SQLITE VFS ARCHITECTURE, FAST `VACUUM`+ZSTD COMPRESSION, INDIVIDUAL BLAKE3 DEDUP & 30-DAY TRASH

### Community 89 - "@capacitor/cli"
Cohesion: 0.50
Nodes (3): config, @capacitor/cli@^8.7.1, @capacitor/cli

### Community 90 - "build-android"
Cohesion: 0.67
Nodes (3): name, runs-on, build-android

### Community 91 - "build-windows"
Cohesion: 0.67
Nodes (3): name, runs-on, build-windows

## Knowledge Gaps
- **2 isolated node(s):** `github.com/krrish1411/aerodrive/backend`, `github.com/krrish1411/aerodrive/desktop`
  These have ≤1 connection - possible missing edges or undocumented components. (Counts symbols only; 439 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **19 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `FEATURES_DONE.md — AeroDrive Verified Completed Features` connect `FEATURES_DONE.md — AeroDrive Verified Completed Features` to `Server`, `repackEntryItem`, `FEATURES_DONE.md — AeroDrive Verified Completed Features`, `apiRequest`, `run`, `VaultBiometricPlugin`, `RunResumableDownload`, `WorkerPool`, `FolderWatcher`, `WorkerRefCache`, `FEATURES_DONE.md — AeroDrive Verified Completed Features`, `AeroDriveService`, `AuthManager`, `context.Context`, `CreateVaultHeader`, `IdleFreeingLRUCache`, `CloudSync`, `VaultKeyHolder`, `ThumbCache`?**
  _High betweenness centrality (0.288) - this node is a cross-community bridge._
- **Are the 61 inferred relationships involving `NewServer()` (e.g. with `TestStaticUIServingAndAuthBoundary()` and `TestHandleUpdateCheckWithMockGitHub()`) actually correct?**
  _`NewServer()` has 61 INFERRED edges - model-reasoned connections that need verification._
- **What connects `github.com/krrish1411/aerodrive/backend`, `github.com/krrish1411/aerodrive/desktop` to the rest of the system?**
  _2 weakly-connected nodes found - possible documentation gaps or missing edges._
- **Should `aerodrive/main.go` be split into smaller, more focused modules?**
  _Cohesion score 0.07721888940163052 - nodes in this community are weakly interconnected._
- **Why does `useSlidingPill()` connect `apiRequest` to `FEATURES_DONE.md — AeroDrive Verified Completed Features`, `ThumbCache`?**
  _High betweenness centrality (0.198) - this node is a cross-community bridge._
- **Should `Server` be split into smaller, more focused modules?**
  _Cohesion score 0.08114929139972821 - nodes in this community are weakly interconnected._
- **Why does `WorkerRefCache` connect `WorkerRefCache` to `aerodrive/main.go`, `FEATURES_DONE.md — AeroDrive Verified Completed Features`, `WorkerPool`, `IdleFreeingLRUCache`?**
  _High betweenness centrality (0.099) - this node is a cross-community bridge._