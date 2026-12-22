# Graph Report - AeroDrive  (2026-12-22)

## Corpus Check
- 223 files · ~110,492 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 24 file(s) not represented in the graph (top: .xml 13, (none) 4, .properties 2)

## Summary
- 1813 nodes · 5867 edges · 105 communities (86 shown, 19 thin omitted)
- Extraction: 84% EXTRACTED · 16% INFERRED · 0% AMBIGUOUS · INFERRED: 930 edges (avg confidence: 0.85)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `6502e03f`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- aerodrive/main.go
- Server
- Manager
- ci.yml
- EngineProcess
- testing.T
- sync.Mutex
- BotManager
- GotdAuthBackend
- repackEntryItem
- react
- SafTransferPlugin.kt
- FEATURES_DONE.md — AeroDrive Verified Completed Features
- App.tsx
- apiRequest
- LoginScreen.tsx
- run
- types.ts
- VaultBiometricPlugin
- RunResumableDownload
- WorkerPool
- react
- FolderWatcher
- .FetchChunkWithRetry
- FEATURES_DONE.md — AeroDrive Verified Completed Features
- AeroDrive
- AeroDriveService
- CHANGELOG.md — AeroDrive Rolling Log (Keep Last 25 Entries)
- ChannelManager
- AeroDrive — Aasan Bhasha Mein Poora Deep-Dive Blueprint (Non-Coder Guide v2)
- cleanup-runs.yml
- GotdAuthBackend
- compilerOptions
- nfpm.yaml
- AuthManager
- context.Context
- dependencies
- CreateVaultHeader
- time.Duration
- BLUEPRINT.md
- release.yml
- CloudSync
- wails.json
- EngineBridgePlugin
- XVI. FRONTEND SPA ARCHITECTURE (REACT 19 + TS + TAILWIND, 10K+ VIRTUALIZED GRID, RICH PLAYER, OFFLINE MODE)
- EngineBridgePlugin
- ExampleInstrumentedTest.java
- QRLoginManager
- ThumbCache
- env
- 2. Core REST API Endpoints
- eslint.config.js
- useDriveStore.ts
- steps
- with
- AGENTS.md — AeroDrive AI Engineering Protocol (v2)
- memzero
- WorkerRefCache
- devDependencies
- PackBuilder
- USER_CONVERSATION.md — AeroDrive Complete Ideation, Audit & Locked Decisions (v2)
- buildTailoredCommand
- IV. TELEGRAM MTPROTO ENGINE, MULTI-BOT POOL, PER-WORKER REFERENCE CACHE & RATE-LIMIT DEFENSE
- package.json
- AppModals.tsx
- version
- api.ts
- VI. LIVE-STREAMED SEEKABLE `.zip` PACKAGING, `> 20` AUTO-ZIP RULE & 1.9 GB VOLUME SPLITTING
- vite.config.ts
- DO_NOT_BREAK.md — AeroDrive Hard Invariants (Max 60 Lines)
- TestFFmpegProbeNeverPanics
- ActivePackManager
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
- WorkerLimiter
- @capacitor/cli
- build-android
- XV. LOCAL HTTP/WEBSOCKET API, VLC BYTE-RANGE MEDIA STREAMER & ERROR CODE CATALOG
- DECISIONS.md
- github.com/krrish1411/aerodrive/backend
- github.com/krrish1411/aerodrive/desktop
- VIII. ZERO-BLOAT CLIENT-ASSISTED THUMBNAIL ENGINE & `.atp`/`.vatp` CLOUD PACKS
- concurrency
- parseBlobRef

## God Nodes (most connected - your core abstractions)
1. `Server` - 89 edges
2. `NewServer()` - 67 edges
3. `apiRequest()` - 54 edges
4. `writeJSON()` - 51 edges
5. `writeError()` - 50 edges
6. `lucide-react` - 41 edges
7. `react` - 41 edges
8. `Manager` - 34 edges
9. `useUiStore` - 34 edges
10. `App()` - 29 edges

## Surprising Connections (you probably didn't know these)
- `Mode B: Hybrid Bot Pool (`worker_mode = "bot_pool"`)` --references--> `WorkerPool`  [INFERRED]
  BLUEPRINT.md → backend/internal/tg/worker_pool.go
- `CHANGELOG.md — AeroDrive Rolling Log (Keep Last 25 Entries)` --references--> `AeroDriveService`  [INFERRED]
  memory/CHANGELOG.md → android/app/src/main/java/com/krrish1411/aerodrive/AeroDriveService.kt
- `FEATURES_DONE.md — AeroDrive Verified Completed Features` --references--> `AeroDriveService`  [INFERRED]
  memory/FEATURES_DONE.md → android/app/src/main/java/com/krrish1411/aerodrive/AeroDriveService.kt
- `CHANGELOG.md — AeroDrive Rolling Log (Keep Last 25 Entries)` --references--> `resetLocalVFSForNewChannel()`  [INFERRED]
  memory/CHANGELOG.md → backend/internal/tg/gotd_channels.go
- `CHANGELOG.md — AeroDrive Rolling Log (Keep Last 25 Entries)` --references--> `ActivePackManager`  [INFERRED]
  memory/CHANGELOG.md → backend/internal/thumbs/active_pack.go

## Import Cycles
- None detected.

## Communities (105 total, 19 thin omitted)

### Community 0 - "aerodrive/main.go"
Cohesion: 0.08
Nodes (19): ghRelease, ghReleaseAsset, UpdateCheckResponse, WSEvent, comparePrerelease(), compareSemver(), parseSemver(), TestCompareSemver() (+11 more)

### Community 1 - "Server"
Cohesion: 0.08
Nodes (27): errorBody, errorEnvelope, Server, wsClient, WSHub, allowsQueryToken(), AuthMiddleware(), extractBearerToken() (+19 more)

### Community 2 - "Manager"
Cohesion: 0.06
Nodes (22): Deps, TestVaultKeyHolderAutoLock(), NewIdleFreeingLRUCache(), NewManager(), stableIno(), NewManager(), TestAdapterInPlaceEditCapAndEveryTimeWarning(), TestIdleFreeingLRUCacheEvictsToZeroMB() (+14 more)

### Community 3 - "ci.yml"
Cohesion: 0.06
Nodes (39): defaults, name, runs-on, steps, concurrency, cancel-in-progress, group, run (+31 more)

### Community 4 - "EngineProcess"
Cohesion: 0.18
Nodes (10): locateServerBinary(), startEngineProcess(), EngineProcess, EngineReady, main(), run(), configureProcAttrs(), stopProc() (+2 more)

### Community 5 - "testing.T"
Cohesion: 0.16
Nodes (31): GenerateLaunchToken(), TestOfflineReadOnlyGuard(), TestStaticUIServingAndAuthBoundary(), TestHandleUpdateCheckWithMockGitHub(), TestQRStartSurvivesRequestContextAndCancelsOnShutdown(), setupTestServer(), TestConfigAndNodeCRUDCycle(), TestHealthAuthAndVaultLocked() (+23 more)

### Community 6 - "sync.Mutex"
Cohesion: 0.23
Nodes (11): recordingBlobFetcher, NewStore(), TestStoreCorruptPreservesFile(), TestStoreMissingReturnsErrNotFound(), TestStoreSealUnsealRoundTripAndNoPlaintext(), TestEncryptedSessionStorageUserAndBotIsolation(), NewGotdAuthBackend(), NewChannelManager() (+3 more)

### Community 7 - "BotManager"
Cohesion: 0.24
Nodes (9): MinimalBotAdminRights(), NewBotManager(), TestBotManagerAddListTestRemove(), TestBotManagerCapAndNilProvisionerGuard(), BotAdminRights, BotInfo, BotManager, BotProvisioner (+1 more)

### Community 8 - "GotdAuthBackend"
Cohesion: 0.18
Nodes (5): fakeQRAuthBackend, AuthUser, fakeAuthBackend, fakeQR2FABackend, PhoneAuthBackend

### Community 9 - "repackEntryItem"
Cohesion: 0.10
Nodes (6): NewLocalFileItem(), LocalFileItem, memUploadItem, repackEntryItem, StreamUploadItem, UploadItem

### Community 10 - "react"
Cohesion: 0.10
Nodes (27): AeroSelect(), AeroSelectOption, AeroSelectProps, AeroSlider(), AeroSliderProps, AeroToggle(), AeroToggleProps, MountStatusDTO (+19 more)

### Community 12 - "FEATURES_DONE.md — AeroDrive Verified Completed Features"
Cohesion: 0.13
Nodes (19): DecryptRange(), deriveFileKey(), EncodeADVCHeader(), EncryptedSize(), makeBlockAAD(), makeBlockNonce(), NewADVCEncryptReader(), ParseADVCHeader() (+11 more)

### Community 13 - "App.tsx"
Cohesion: 0.08
Nodes (37): @capacitor/core@^8.7.1, App(), handleConfirmUpload(), submitCreateFolder(), SettingsView, VaultTopBanner(), VaultUnlockGate(), handleUnlock() (+29 more)

### Community 14 - "apiRequest"
Cohesion: 0.10
Nodes (23): MoveFolderModal(), handleMove(), handleSubmit(), computeColumns(), VirtualFileGrid(), clearSelection(), handlePaste(), handleTrash() (+15 more)

### Community 15 - "LoginScreen.tsx"
Cohesion: 0.11
Nodes (18): LoginScreen, ApiGuideModal(), handleSubmit(), ApiGuideModalProps, LoginScreen(), handlePhoneSubmit(), LoginScreenProps, LoginTab (+10 more)

### Community 17 - "run"
Cohesion: 0.12
Nodes (22): detectUIDir(), main(), run(), newCloudSyncWire(), Load(), Save(), TestLoadCorruptJSONReturnsError(), TestLoadMissingReturnsDefaults() (+14 more)

### Community 18 - "types.ts"
Cohesion: 0.14
Nodes (19): LocalCacheResetSection(), SettingsAppearanceAndStorage(), THEME_OPTIONS, BASE_TABS, SettingsTab, SettingsView(), UpdateAndNoticeSection(), ConflictDiffModalProps (+11 more)

### Community 19 - "VaultBiometricPlugin"
Cohesion: 0.17
Nodes (3): VaultBiometricPlugin, AuthenticationCallback, AuthenticationCallback

### Community 20 - "RunResumableDownload"
Cohesion: 0.18
Nodes (13): RunResumableDownload(), TestResumableDownloadDropAndResumeAt50Pct(), NewRAMBudgetPool(), NewRAMBudgetPoolWithSlots(), TestRAMPoolBudgetBackpressureAndSensitiveZeroing(), TestRAMPoolReorderRingOutOfOrderSequentialFlush(), TestReorderRingCancelUnblocksPushAndDrain(), NewReorderRing() (+5 more)

### Community 21 - "WorkerPool"
Cohesion: 0.24
Nodes (6): NewWorkerPool(), TestWorkerPoolGracefulDrainRemove(), TestWorkerPoolRoutingFloodSkipAndFallback(), TransferMode, Worker, WorkerPool

### Community 22 - "react"
Cohesion: 0.14
Nodes (22): FileActionMenu(), FileActionMenuProps, FileCardProps, MoveFolderModalProps, RenameModal(), RenameModalProps, SelectionActionBar(), SelectionActionBarProps (+14 more)

### Community 23 - "FolderWatcher"
Cohesion: 0.29
Nodes (6): ShouldIgnorePath(), TestFolderWatcherLoadAndWatchAndIdempotentClose(), TestFolderWatcherSettleAndCRUD(), NewFolderWatcher(), FolderWatcher, SyncFolder

### Community 24 - ".FetchChunkWithRetry"
Cohesion: 0.18
Nodes (8): cloneLocation(), isFileReferenceError(), NewWorkerRefCache(), TestWorkerRefCacheFileReferenceExpiredSelfHealing(), TestWorkerRefCacheSingleflightCoalescingAndIsolation(), ChunkFetcher, fakeChunkFetcher, RefResolver

### Community 25 - "FEATURES_DONE.md — AeroDrive Verified Completed Features"
Cohesion: 0.10
Nodes (32): CheckAndLinkIndividualDedup(), ListRepackCandidates(), CompressSnapshot(), readSnapshot(), RestoreSnapshot(), CreateFolder(), GetNode(), ListNodes() (+24 more)

### Community 26 - "AeroDrive"
Cohesion: 0.10
Nodes (20): 1. Build Frontend, 2. Build Pure-Go Backend Server, 3. Build Native Desktop App (Linux), 4. Run Tests, AeroDrive, Android, Arch Linux / CachyOS / EndeavourOS, Architecture (+12 more)

### Community 28 - "CHANGELOG.md — AeroDrive Rolling Log (Keep Last 25 Entries)"
Cohesion: 0.13
Nodes (14): countingReader, pruneOldVFSSnapshots(), ComputeBLAKE3Stream(), NewGotdBlobStore(), TestGotdBlobStoreValidationAndUnconfiguredSession(), randomInt64(), resolveChannelInputPeer(), initApiFromRuntime() (+6 more)

### Community 29 - "ChannelManager"
Cohesion: 0.17
Nodes (10): extractCreatedChannel(), findChannelByID(), resetLocalVFSForNewChannel(), extractSentMsgID(), resolveInputChannel(), resolveMessageDocument(), ChannelManager, StorageChannelsResponse (+2 more)

### Community 30 - "AeroDrive — Aasan Bhasha Mein Poora Deep-Dive Blueprint (Non-Coder Guide v2)"
Cohesion: 0.11
Nodes (18): 10. Rich Media Player, VLC Fallback & Offline Read-Only Mode, 11. Safe Delete (30-Day Trash), Individual Dedup, Sync & Desktop Mount, 12. AI (Gemini Neon + Helium) Se Low Tokens Mein App Banwane Ka Exact Tareeka, 1. AeroDrive Asal Mein Kya Hai? (Big Picture), 2.1 Developer Ki Keys Share Kyun Nahi Karni?, 2. Login, `api_id` / `api_hash` Security Aur Privacy Guarantee, 3. Telegram Ke Andar Data Kaise Organized Rahega?, 4. Dual Database Secret (Vault Ke File Names Bhi 100% Secret!) (+10 more)

### Community 31 - "cleanup-runs.yml"
Cohesion: 0.11
Nodes (18): GH_TOKEN, REPO, jobs, prune-runs, name, on, schedule, workflow_dispatch (+10 more)

### Community 32 - "GotdAuthBackend"
Cohesion: 0.31
Nodes (6): friendlyMTProtoAuthError(), isAuthRestartError(), maskPhone(), TestIs2FANeededDetectsGotdErrPasswordAuthNeeded(), is2FANeeded(), GotdAuthBackend

### Community 33 - "compilerOptions"
Cohesion: 0.12
Nodes (16): compilerOptions, allowImportingTsExtensions, isolatedModules, jsx, lib, module, moduleDetection, moduleResolution (+8 more)

### Community 34 - "nfpm.yaml"
Cohesion: 0.12
Nodes (16): arch, contents, dst, file_info, src, type, description, mode (+8 more)

### Community 35 - "AuthManager"
Cohesion: 0.25
Nodes (10): NewAuthManager(), maskAPIHash(), normalizePhone(), TestAuthFlowPhoneOTP2FAAndLogout(), TestAuthFlowWrapped2FAError(), TestQRLogin2FARequiredTransitionsToAwaiting2FA(), TestUnverifiedSessionBlobNotLoggedIn(), NewQRLoginManager() (+2 more)

### Community 36 - "context.Context"
Cohesion: 0.17
Nodes (8): EnsureStorageGroup(), loadTopologyFromMeta(), wrapBootstrapErr(), memBlobFetcher, BootstrapAPI, fakeBootstrapAPI, MetaStore, SQLMetaStore

### Community 37 - "dependencies"
Cohesion: 0.12
Nodes (16): dependencies, @capacitor/android@^8.7.1, @fontsource/inter@^5.2.5, @fontsource/jetbrains-mono@^5.2.5, lucide-react@^0.487.0, pdfjs-dist@^5.1.91, qrcode@^1.5.4, react@^19.1.0 (+8 more)

### Community 38 - "CreateVaultHeader"
Cohesion: 0.25
Nodes (15): writeVaultHeaderAtomic(), DeriveSeedKEK(), GenerateMnemonic24(), ValidateMnemonic24(), TestValidatePasswordRules(), TestVaultHeaderBIP39AndPasswordChange(), DerivePasswordKEK(), ValidatePassword() (+7 more)

### Community 39 - "time.Duration"
Cohesion: 0.25
Nodes (6): NewCommitQueue(), parseFloodWait(), TestRateLimitCommitQueueSpacingAndCancel(), mockRangeFetcher, CommitQueue, fakeRefResolver

### Community 40 - "BLUEPRINT.md"
Cohesion: 0.15
Nodes (12): 11.1 Zero-Bandwidth Virtual Overlay Operations, 11.2 User-Configurable Dead-Byte Repack Engine (`core/archive/repack.go`), 14.1 Desktop Folder Watcher (`core/pcsync/watcher.go`), 14.2 Android Folder Auto-Sync (`SAFBridge` + `WorkManager`), 9.1 Fast Maximum DB Compression (`VACUUM` + Pure-Go Zstd), 9.2 Strict Individual-File-Only BLAKE3 Deduplication, 9.3 30-Day Trash & Safe `ref_count` Lifecycle, BLUEPRINT.md — AeroDrive Exhaustive Technical Architecture & Engineering Bible (v2.0) (+4 more)

### Community 41 - "release.yml"
Cohesion: 0.13
Nodes (14): name, runs-on, name, runs-on, jobs, build-linux, build-windows, publish-release (+6 more)

### Community 42 - "CloudSync"
Cohesion: 0.13
Nodes (15): EncodeDeltasZstd(), NewCloudSync(), AppendDelta(), FormatSyncCaption(), ListPendingDeltas(), MarkDeltasUploaded(), ParseSyncCaption(), ReconcileDeltas() (+7 more)

### Community 43 - "wails.json"
Cohesion: 0.14
Nodes (13): author, name, frontend:build, frontend:dev:serverUrl, frontend:dir, frontend:install, info, comments (+5 more)

### Community 45 - "XVI. FRONTEND SPA ARCHITECTURE (REACT 19 + TS + TAILWIND, 10K+ VIRTUALIZED GRID, RICH PLAYER, OFFLINE MODE)"
Cohesion: 0.25
Nodes (8): 16.1 State Management & Render-Storm Prevention, 16.2 10,000+ Files 60 FPS Virtualization Architecture, 16.3 Feature-Rich Built-In Media Player (`ui/src/features/media/`), 16.4 Offline Read-Only Mode (`ui/src/components/OfflineBanner.tsx`), XVI. FRONTEND SPA ARCHITECTURE (REACT 19 + TS + TAILWIND, 10K+ VIRTUALIZED GRID, RICH PLAYER, OFFLINE MODE), loadSubtitle(), createVttBlobUrl(), srtToVtt()

### Community 48 - "QRLoginManager"
Cohesion: 0.35
Nodes (4): TestQRLoginStartAndCancel(), formatQRLoginURI(), QRLoginManager, QRState

### Community 49 - "ThumbCache"
Cohesion: 0.29
Nodes (5): NewThumbCache(), safeFileName(), TestThumbCacheHydratesDiskLRUOnRestartAndHardensFilename(), TestThumbCacheNormalDiskAndVaultRAMWipe(), ThumbCache

### Community 50 - "env"
Cohesion: 0.17
Nodes (12): AERODRIVE_VERSION, ANDROID_KEY_ALIAS, ANDROID_KEY_PASSWORD, ANDROID_KEYSTORE_BASE64, ANDROID_KEYSTORE_PASSWORD, ANDROID_KEYSTORE_PATH, APPIMAGE_EXTRACT_AND_RUN, GH_TOKEN (+4 more)

### Community 51 - "2. Core REST API Endpoints"
Cohesion: 0.17
Nodes (11): 1. Local Server, Auth & Security Contract, 2.1 Auth, Credentials, QR Login & Local Config Transfer, 2.2 VFS Browser, Categories, Playback State & Offline Search, 2.3 Transfers (3 Zero-SSD Upload Intakes, Resume Downloads, Stream & Repack), 2.4 Vault Security, 2.5 VFS Sync, PC Sync, Desktop Mount & Settings, 2. Core REST API Endpoints, 3. Shared DTO Shapes (+3 more)

### Community 52 - "eslint.config.js"
Cohesion: 0.18
Nodes (10): @eslint/js@^9.24.0, eslint-plugin-react-hooks@^5.2.0, eslint-plugin-react-refresh@^0.4.19, globals@^16.0.0, typescript-eslint@^8.30.1, @eslint/js, eslint-plugin-react-hooks, eslint-plugin-react-refresh (+2 more)

### Community 53 - "useDriveStore.ts"
Cohesion: 0.18
Nodes (10): TrashAndRepackView, HoldToConfirmButton(), HoldToConfirmButtonProps, FileCategory, RepackCandidateDTO, StorageStatsDTO, BreadcrumbItem, DriveState (+2 more)

### Community 54 - "steps"
Cohesion: 0.40
Nodes (11): steps, steps, steps, steps, id, if, name, run (+3 more)

### Community 55 - "with"
Cohesion: 0.17
Nodes (12): with, cache, cache-dependency-path, cache-read-only, distribution, go-version-file, if-no-files-found, java-version (+4 more)

### Community 56 - "AGENTS.md — AeroDrive AI Engineering Protocol (v2)"
Cohesion: 0.20
Nodes (9): 1. MANDATORY PRE-TASK READ ORDER (BEFORE ANY TASK), 1A. GRAPH-FIRST, LOW-TOKEN WORKFLOW (GRAPHIFY), 2. ROLE SPLIT (NEON PLANNER vs HELIUM WORKER), 3. BEFORE EDITING CODE (MANDATORY PRE-FLIGHT), 4. STRICT CODE HYGIENE & TOKEN-SAVING LAWS, 5. AUTOMATIC POST-UPDATE MEMORY SYNC (WITHOUT BEING ASKED), 6. MANDATORY RESPONSE FOOTER, 7. FIRST-TIME BOOTSTRAP RULE (+1 more)

### Community 57 - "memzero"
Cohesion: 0.13
Nodes (17): ExportAeroConfig(), ImportAeroConfig(), deriveMachineKey(), SetAndroidWrappingKey(), deriveMachineKey(), loadOrCreateSalt(), readLinuxMachineID(), deriveMachineKey() (+9 more)

### Community 58 - "WorkerRefCache"
Cohesion: 0.20
Nodes (9): 20.1 Mandatory Automated Test Suites, 20.2 Target Performance Benchmarks (v1 Release Gate), 20.3 Phased Build Roadmap (Neon Planner -> Helium Worker Micro-Tasks), XIX. COMPREHENSIVE FAILURE MODE, DISASTER RECOVERY & EDGE-CASE MATRIX, XX. VERIFICATION STRATEGY, STRESS TESTS, BENCHMARKS & PHASE-BY-PHASE EXECUTION PLAN, cacheEntry, cachedRef, refKey (+1 more)

### Community 59 - "devDependencies"
Cohesion: 0.18
Nodes (11): devDependencies, eslint@^9.24.0, tailwindcss@^4.1.4, @types/qrcode@^1.5.5, @types/react-dom@^19.1.0, typescript@^5.8.3, eslint, tailwindcss (+3 more)

### Community 60 - "PackBuilder"
Cohesion: 0.40
Nodes (7): BuildPack(), ExtractFromPack(), NewPackBuilder(), TestPackBuilderAndEncryptedVATP(), BuiltPack, PackBuilder, ThumbItem

### Community 61 - "USER_CONVERSATION.md — AeroDrive Complete Ideation, Audit & Locked Decisions (v2)"
Cohesion: 0.20
Nodes (9): Final 5 User Decisions Locked for v2, Resolved Architectural Details, Stage 1 — Initial Vision & Core Requirements (User), Stage 2 — First Round Q&A & Locked Core Decisions, Stage 3 — Official Telegram Docs Audit, Go Lock & Deep Gap Resolution, Stage 4 — High-Reasoning Architectural Audit (7 Major Traps Fixed & 5 Final Decisions), Stage 5 — Final v2 Delivery, USER_CONVERSATION.md — AeroDrive Complete Ideation, Audit & Locked Decisions (v2) (+1 more)

### Community 62 - "buildTailoredCommand"
Cohesion: 0.14
Nodes (8): buildTailoredCommand(), TestBuildTailoredCommand(), RecommendedWindow(), TestRAMPoolRecommendedWindow(), ResolveEffectiveMode(), TestChooseZipMethod(), TestResolveEffectiveModeAutoZip(), ChooseZipMethod()

### Community 63 - "IV. TELEGRAM MTPROTO ENGINE, MULTI-BOT POOL, PER-WORKER REFERENCE CACHE & RATE-LIMIT DEFENSE"
Cohesion: 0.22
Nodes (9): 4.1 Official Telegram MTProto Specifications (Hard Rules), 4.2 Dual Worker Pool Design (Single Account vs Hybrid Bot Pool), 4.3 Per-Worker MTProto Reference Cache (The Multi-Bot Bug Fix), 4.4 Global Adaptive `FLOOD_WAIT` Coordinator & `sendMedia` FIFO Queue, IV. TELEGRAM MTPROTO ENGINE, MULTI-BOT POOL, PER-WORKER REFERENCE CACHE & RATE-LIMIT DEFENSE, Mode A: Single User Account (`worker_mode = "single"`), Mode B: Hybrid Bot Pool (`worker_mode = "bot_pool"`), Resolution & Auto-Refresh Flow (+1 more)

### Community 64 - "package.json"
Cohesion: 0.29
Nodes (6): @types/react@^19.1.0, name, private, type, version, @types/react

### Community 65 - "AppModals.tsx"
Cohesion: 0.06
Nodes (29): NewFolderModal(), NewFolderModalProps, UploadDecisionModal(), UploadDecisionModalProps, QrConfigTransferModalProps, StorageChannelModal(), StorageChannelModalProps, StorageChannelsResponse (+21 more)

### Community 66 - "version"
Cohesion: 0.22
Nodes (9): version, on, push, workflow_dispatch, tags, default, description, required (+1 more)

### Community 67 - "api.ts"
Cohesion: 0.12
Nodes (18): FileCard(), clearPressTimer(), handleTouchMove(), handleTouchStart(), NodeIcon(), TransferDrawer(), TransferDrawerProps, TransferRow() (+10 more)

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

### Community 72 - "ActivePackManager"
Cohesion: 0.39
Nodes (4): NewActivePackManager(), ActivePackEntry, ActivePackManager, ActivePackState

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

### Community 88 - "WorkerLimiter"
Cohesion: 0.53
Nodes (4): NewWorkerLimiter(), TestRateLimitFloodWaitAndPremiumWait(), selectLeastInFlight(), WorkerLimiter

### Community 89 - "@capacitor/cli"
Cohesion: 0.50
Nodes (3): config, @capacitor/cli@^8.7.1, @capacitor/cli

### Community 90 - "build-android"
Cohesion: 0.67
Nodes (3): name, runs-on, build-android

### Community 91 - "XV. LOCAL HTTP/WEBSOCKET API, VLC BYTE-RANGE MEDIA STREAMER & ERROR CODE CATALOG"
Cohesion: 0.67
Nodes (3): 15.1 Zero-Copy VLC & Built-In Media Range Streamer (`core/api/stream.go`), 15.2 Complete API Error Code Reference, XV. LOCAL HTTP/WEBSOCKET API, VLC BYTE-RANGE MEDIA STREAMER & ERROR CODE CATALOG

### Community 102 - "VIII. ZERO-BLOAT CLIENT-ASSISTED THUMBNAIL ENGINE & `.atp`/`.vatp` CLOUD PACKS"
Cohesion: 0.67
Nodes (3): 8.1 Zero-Bloat Generation Matrix (No 80 MB Bundled `ffmpeg`!), 8.2 Cloud Thumbnail Pack Format (`.atp` & `.vatp`), VIII. ZERO-BLOAT CLIENT-ASSISTED THUMBNAIL ENGINE & `.atp`/`.vatp` CLOUD PACKS

### Community 103 - "concurrency"
Cohesion: 0.67
Nodes (3): concurrency, cancel-in-progress, group

## Knowledge Gaps
- **2 isolated node(s):** `github.com/krrish1411/aerodrive/backend`, `github.com/krrish1411/aerodrive/desktop`
  These have ≤1 connection - possible missing edges or undocumented components. (Counts symbols only; 448 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **19 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `FEATURES_DONE.md — AeroDrive Verified Completed Features` connect `FEATURES_DONE.md — AeroDrive Verified Completed Features` to `Server`, `Manager`, `sync.Mutex`, `BotManager`, `repackEntryItem`, `FEATURES_DONE.md — AeroDrive Verified Completed Features`, `LoginScreen.tsx`, `run`, `VaultBiometricPlugin`, `RunResumableDownload`, `WorkerPool`, `FolderWatcher`, `AeroDriveService`, `CHANGELOG.md — AeroDrive Rolling Log (Keep Last 25 Entries)`, `AuthManager`, `context.Context`, `CreateVaultHeader`, `time.Duration`, `CloudSync`, `QRLoginManager`, `WorkerRefCache`?**
  _High betweenness centrality (0.190) - this node is a cross-community bridge._
- **Are the 63 inferred relationships involving `NewServer()` (e.g. with `TestStaticUIServingAndAuthBoundary()` and `TestHandleUpdateCheckWithMockGitHub()`) actually correct?**
  _`NewServer()` has 63 INFERRED edges - model-reasoned connections that need verification._
- **What connects `github.com/krrish1411/aerodrive/backend`, `github.com/krrish1411/aerodrive/desktop` to the rest of the system?**
  _2 weakly-connected nodes found - possible documentation gaps or missing edges._
- **Should `aerodrive/main.go` be split into smaller, more focused modules?**
  _Cohesion score 0.07667170657952495 - nodes in this community are weakly interconnected._
- **Why does `CHANGELOG.md — AeroDrive Rolling Log (Keep Last 25 Entries)` connect `CHANGELOG.md — AeroDrive Rolling Log (Keep Last 25 Entries)` to `App.tsx`, `apiRequest`, `LoginScreen.tsx`, `types.ts`, `react`, `FEATURES_DONE.md — AeroDrive Verified Completed Features`, `AeroDriveService`, `ChannelManager`, `GotdAuthBackend`, `AuthManager`, `EngineBridgePlugin`, `ThumbCache`, `memzero`, `api.ts`, `ActivePackManager`?**
  _High betweenness centrality (0.185) - this node is a cross-community bridge._
- **Should `Server` be split into smaller, more focused modules?**
  _Cohesion score 0.07912087912087912 - nodes in this community are weakly interconnected._
- **Why does `useSlidingPill()` connect `LoginScreen.tsx` to `types.ts`, `FEATURES_DONE.md — AeroDrive Verified Completed Features`, `CHANGELOG.md — AeroDrive Rolling Log (Keep Last 25 Entries)`?**
  _High betweenness centrality (0.116) - this node is a cross-community bridge._