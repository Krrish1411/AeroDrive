package api

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"sync"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/config"
	"github.com/krrish1411/aerodrive/backend/internal/engine"
	"github.com/krrish1411/aerodrive/backend/internal/pcsync"
	"github.com/krrish1411/aerodrive/backend/internal/secrets"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

// Server serves the AeroDrive REST API and WebSocket telemetry strictly on 127.0.0.1.
type Server struct {
	version     string
	token       string
	paths       config.Paths
	cfgMu       sync.RWMutex
	cfg         config.AppConfig
	normalDB    *vfs.NormalDB
	localDB     *vfs.LocalDB
	ownsLocalDB bool
	secrets     *secrets.Store

	tgDeps
	vaultDeps
	syncDeps
	runtimeState
}

func NewServer(deps Deps) (*Server, error) {
	if deps.Token == "" {
		return nil, fmt.Errorf("api.newServer: empty launch token")
	}
	if deps.NormalDB == nil || deps.VaultDB == nil {
		return nil, fmt.Errorf("api.newServer: normalDB and vaultDB are required")
	}

	baseCtx, baseCancel := context.WithCancel(context.Background())
	localDB := deps.LocalDB
	ownsLocalDB := false
	if localDB == nil {
		localPath := filepath.Join(filepath.Dir(deps.NormalDB.Path()), "local_state.db")
		opened, lErr := vfs.OpenLocalDB(baseCtx, localPath)
		if lErr != nil {
			baseCancel()
			return nil, fmt.Errorf("api.newServer: open local_state.db: %w", lErr)
		}
		localDB = opened
		ownsLocalDB = true
	}
	s := &Server{
		version: deps.Version, token: deps.Token, paths: deps.Paths, cfg: deps.Config,
		normalDB: deps.NormalDB, localDB: localDB, ownsLocalDB: ownsLocalDB, secrets: deps.Secrets,
		tgDeps: tgDeps{
			authMgr: deps.AuthMgr, qrMgr: deps.QRMgr, botMgr: deps.BotMgr,
			blobFetcher: deps.BlobFetcher, commitVol: deps.CommitVol,
			deleteMsgs: deps.DeleteMessages, postOpsEv: deps.PostOpsEvent, postOpsEvKey: deps.PostOpsEventWithKey,
			rebuildFromTG: deps.RebuildFromTG, startTGClient: deps.StartTGClient, resetTGClient: deps.ResetTGClient,
			channelMgr: deps.ChannelMgr, probeChannelFiles: deps.ProbeChannelFiles,
		},
		vaultDeps: vaultDeps{
			vaultDB: deps.VaultDB, vaultHolder: deps.VaultHolder, vaultKeyFn: deps.VaultKeyFn,
			vaultThumbWipe: deps.VaultThumbWipe, vaultThumbFlush: deps.VaultThumbFlush,
		},
		syncDeps: syncDeps{
			cloudSync: deps.CloudSync, pcSync: deps.PCSync, setTransferMode: deps.SetTransferMode,
			mountMgr: deps.MountMgr, syncPullFn: deps.SyncPullFn, listSnapshots: deps.ListSnapshots,
			restoreSnapshot: deps.RestoreSnapshot, thumbCache: deps.ThumbCache,
			streamCache: engine.NewStreamChunkCache(engine.DefaultStreamCacheBytes),
			thumbSync:   deps.ThumbSync, thumbPrune: deps.ThumbPrune,
		},
		runtimeState: runtimeState{
			hub: NewWSHub(), pauseGate: newTransferPauseGate(),
			ramPurger: newRAMPurger(purgeIdlePackCache), baseCtx: baseCtx, baseCancel: baseCancel,
		},
	}
	cleanupOrphanZipSpools(deps.Paths.DataDir)
	s.hub.SetOnConnect(func(c *wsClient) {
		online, offlineMode := s.CurrentNetworkStatus()
		s.hub.SendToClient(c, "network.status", map[string]any{"online": online, "offline_mode": offlineMode})
	})

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	mux.HandleFunc("GET /api/v1/config", s.handleGetConfig)
	mux.HandleFunc("PATCH /api/v1/config", s.handlePatchConfig)
	mux.HandleFunc("GET /api/v1/stats", s.handleGetStats)
	mux.HandleFunc("GET /api/v1/system/update-check", s.handleUpdateCheck)
	mux.HandleFunc("POST /api/v1/system/net-check", s.handleNetCheck)
	mux.HandleFunc("POST /api/v1/system/purge-ram", s.handlePurgeRAM)

	mux.HandleFunc("GET /api/v1/auth/status", s.handleAuthStatus)
	mux.HandleFunc("POST /api/v1/auth/credentials", s.handleAuthCredentials)
	mux.HandleFunc("POST /api/v1/auth/phone", s.handleAuthPhone)
	mux.HandleFunc("POST /api/v1/auth/otp", s.handleAuthOTP)
	mux.HandleFunc("POST /api/v1/auth/2fa", s.handleAuth2FA)
	mux.HandleFunc("POST /api/v1/auth/qr/start", s.handleAuthQRStart)
	mux.HandleFunc("POST /api/v1/auth/qr/cancel", s.handleAuthQRCancel)
	mux.HandleFunc("POST /api/v1/auth/logout", s.handleAuthLogout)

	mux.HandleFunc("GET /api/v1/bots", s.handleListBots)
	mux.HandleFunc("POST /api/v1/bots", s.handleAddBot)
	mux.HandleFunc("DELETE /api/v1/bots/{id}", s.handleDeleteBot)
	mux.HandleFunc("POST /api/v1/bots/{id}/test", s.handleTestBot)

	mux.HandleFunc("POST /api/v1/stream/ticket", s.handleIssueStreamTicket)
	mux.HandleFunc("GET /api/v1/stream/{drive}/{nodeId}", s.handleStreamNode)
	mux.HandleFunc("GET /api/v1/thumbs/{drive}/{nodeId}", s.handleGetThumb)
	mux.HandleFunc("POST /api/v1/thumbs/clear-cache", s.handleClearThumbCache)
	mux.HandleFunc("PATCH /api/v1/nodes/{id}/playback", s.handleUpdatePlayback)
	mux.HandleFunc("GET /api/v1/repack/candidates", s.handleRepackCandidates)
	mux.HandleFunc("POST /api/v1/repack/folder/{nodeId}", s.handleRepackFolder)
	mux.HandleFunc("POST /api/v1/repack/{blobId}", s.handleRepackVolume)
	mux.HandleFunc("POST /api/v1/transfers/upload", s.handleStreamUpload)
	mux.HandleFunc("POST /api/v1/transfers/check-dedup", s.handleCheckDedup)
	mux.HandleFunc("POST /api/v1/transfers/upload-zip", s.handleZipBundleUpload)
	mux.HandleFunc("POST /api/v1/transfers/upload-local-dir", s.handleUploadLocalDir)
	mux.HandleFunc("POST /api/v1/transfers/upload-local-paths", s.handleUploadLocalPaths)
	mux.HandleFunc("POST /api/v1/transfers/inspect-local-paths", s.handleInspectLocalPaths)
	mux.HandleFunc("POST /api/v1/transfers/inspect-local-dir", s.handleInspectLocalDir)
	mux.HandleFunc("POST /api/v1/transfers/{jobId}/cancel", s.handleCancelTransfer)
	mux.HandleFunc("POST /api/v1/transfers/{id}/pause", s.handlePauseTransfer)
	mux.HandleFunc("POST /api/v1/transfers/{id}/resume", s.handleResumeTransfer)
	mux.HandleFunc("GET /api/v1/transfers/status", s.handleTransfersStatus)
	mux.HandleFunc("POST /api/v1/transfers/pause-all", s.handlePauseAllTransfers)
	mux.HandleFunc("POST /api/v1/transfers/resume-all", s.handleResumeAllTransfers)
	mux.HandleFunc("POST /api/v1/transfers/download", s.handleDownloadToDisk)
	mux.HandleFunc("POST /api/v1/transfers/download-batch", s.handleDownloadBatch)
	mux.HandleFunc("GET /api/v1/transfers/download-batch-zip", s.handleDownloadBatchZip)

	s.registerStorageAndVFSRoutes(mux)
	mux.HandleFunc("GET /api/v1/sync/conflicts", s.handleListConflicts)
	mux.HandleFunc("POST /api/v1/sync/conflicts/{id}/resolve", s.handleResolveConflict)
	mux.HandleFunc("POST /api/v1/sync/push", s.handleSyncPush)
	mux.HandleFunc("POST /api/v1/sync/pull", s.handleSyncPull)

	mux.HandleFunc("GET /api/v1/pcsync/folders", s.handleListPCSyncFolders)
	mux.HandleFunc("POST /api/v1/pcsync/folders", s.handleAddPCSyncFolder)
	mux.HandleFunc("DELETE /api/v1/pcsync/folders/{id}", s.handleDeletePCSyncFolder)
	mux.HandleFunc("POST /api/v1/pcsync/scan", s.handlePCSyncScan)
	mux.HandleFunc("POST /api/v1/pcsync/repack", s.handlePCSyncRepack)

	mux.HandleFunc("GET /api/v1/nodes", s.handleListNodes)
	mux.HandleFunc("GET /api/v1/nodes/{id}", s.handleGetNode)
	mux.HandleFunc("POST /api/v1/nodes/folder", s.handleCreateFolder)
	mux.HandleFunc("PATCH /api/v1/nodes/{id}", s.handlePatchNode)
	mux.HandleFunc("POST /api/v1/nodes/trash", s.handleTrashNodes)
	mux.HandleFunc("POST /api/v1/nodes/restore", s.handleRestoreNodes)
	mux.HandleFunc("POST /api/v1/nodes/copy", s.handleCopyNodes)
	mux.HandleFunc("POST /api/v1/nodes/delete", s.handleDeleteNodes)
	mux.HandleFunc("POST /api/v1/shutdown", s.handleShutdown)

	mux.HandleFunc("GET /ws", s.hub.ServeWS)

	apiHandler := LoopbackCORSMiddlewareForPort(s.boundPort, AuthMiddlewareWithEpochs(s.token, s.vaultEpoch.Load, s.authEpoch.Load, OfflineGuardMiddleware(s.IsOffline, mux)))
	handler := LoopbackHostMiddleware(wrapStaticHandler(deps.UIDir, apiHandler))
	s.hub.SetAllowedPortFn(s.boundPort)
	s.httpSrv = &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}
	return s, nil
}

// VaultEpoch returns the current Vault stream-ticket epoch.
func (s *Server) VaultEpoch() uint64 { return s.vaultEpoch.Load() }
// BumpVaultEpoch rotates the Vault stream-ticket epoch, revoking existing external Vault tickets.
func (s *Server) BumpVaultEpoch() { s.vaultEpoch.Add(1); ClearVaultThumbNegCache() }
// BumpAuthEpoch rotates the Normal-drive stream-ticket epoch on logout/session expiry/API change.
func (s *Server) BumpAuthEpoch() { s.authEpoch.Add(1) }
// SetMountPolicyFunc wires live mount policy updates from config PATCH/import.
func (s *Server) SetMountPolicyFunc(fn func(capMB int, showWarning bool)) { s.setMountPolicy = fn }
// SetPCSyncUploader wires the live PC-Sync uploader so routes share the same lifecycle/DB.
func (s *Server) SetPCSyncUploader(u *pcsync.SyncUploader) { s.pcSyncUploader = u }
// SetNetworkOffline updates the live MTProto connectivity flag used by OfflineGuardMiddleware.
func (s *Server) SetNetworkOffline(offline bool) { if s.pauseGate != nil { s.pauseGate.SetNetworkOffline(offline) } }

// IsOffline reports whether either manual OfflineMode or network disconnection is active.
func (s *Server) IsOffline() bool {
	if s.pauseGate != nil && s.pauseGate.IsNetworkOffline() { return true }
	s.cfgMu.RLock()
	manual := s.cfg.OfflineMode
	s.cfgMu.RUnlock()
	return manual
}
// Hub returns the server's WebSocket event hub.
func (s *Server) Hub() *WSHub { return s.hub }
// NormalDB returns the Normal Drive SQLite handle.
func (s *Server) NormalDB() *vfs.NormalDB { return s.normalDB }
func (s *Server) localStateDB() *sql.DB {
	if s == nil || s.localDB == nil { return nil }
	return s.localDB.DB()
}

// Start binds strictly to 127.0.0.1:<port> and starts serving in a goroutine.
func (s *Server) Start(port int) (net.Addr, error) {
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	ln, err := net.Listen("tcp4", addr)
	if err != nil {
		return nil, fmt.Errorf("api.server.start: listen %s: %w", addr, err)
	}
	if tcpAddr, ok := ln.Addr().(*net.TCPAddr); ok {
		s.boundPortVal.Store(int32(tcpAddr.Port))
	}
	if s.baseCtx != nil {
		s.startRAMTelemetryTicker(s.baseCtx)
		go s.ramPurger.StartIdleLoop(s.baseCtx.Done())
	}
	go s.serveHTTP(ln)
	return ln.Addr(), nil
}

func (s *Server) boundPort() int {
	return int(s.boundPortVal.Load())
}
