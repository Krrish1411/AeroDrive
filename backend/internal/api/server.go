package api

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/krrish1411/aerodrive/backend/internal/config"
	"github.com/krrish1411/aerodrive/backend/internal/crypto"
	"github.com/krrish1411/aerodrive/backend/internal/engine"
	"github.com/krrish1411/aerodrive/backend/internal/mount"
	"github.com/krrish1411/aerodrive/backend/internal/pcsync"
	"github.com/krrish1411/aerodrive/backend/internal/secrets"
	"github.com/krrish1411/aerodrive/backend/internal/syncer"
	"github.com/krrish1411/aerodrive/backend/internal/tg"
	"github.com/krrish1411/aerodrive/backend/internal/thumbs"
	"github.com/krrish1411/aerodrive/backend/internal/vfs"
)

// Deps supplies all runtime dependencies required by the local loopback HTTP/WS server.
type Deps struct {
	Version     string
	Token       string
	UIDir       string
	Paths       config.Paths
	Config      config.AppConfig
	NormalDB    *vfs.NormalDB
	LocalDB     *vfs.LocalDB
	VaultDB     *vfs.VaultDB
	VaultHolder *crypto.VaultKeyHolder
	Secrets     *secrets.Store
	AuthMgr     *tg.AuthManager
	QRMgr       *tg.QRLoginManager
	BotMgr      *tg.BotManager
	BlobFetcher engine.BlobRangeFetcher
	CommitVol      engine.VolumeCommitFunc
	DeleteMessages func(ctx context.Context, channelID int64, msgIDs []int) error
	PostOpsEvent   func(ctx context.Context, text string) (int64, error)
	VaultKeyFn  func() ([]byte, error)
	CloudSync   *syncer.CloudSync
	PCSync      *pcsync.FolderWatcher
	ThumbCache  *thumbs.ThumbCache
	ThumbSync   func(ctx context.Context, drive, nodeID string, thumb []byte)
	SyncPullFn  func(ctx context.Context) (tg.VFSPullResult, error)
	MountMgr    *mount.Manager
	ChannelMgr  *tg.ChannelManager
}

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
	vaultDB     *vfs.VaultDB
	vaultHolder *crypto.VaultKeyHolder
	secrets     *secrets.Store
	authMgr     *tg.AuthManager
	qrMgr       *tg.QRLoginManager
	botMgr      *tg.BotManager
	blobFetcher engine.BlobRangeFetcher
	commitVol   engine.VolumeCommitFunc
	deleteMsgs  func(ctx context.Context, channelID int64, msgIDs []int) error
	postOpsEv   func(ctx context.Context, text string) (int64, error)
	vaultKeyFn  func() ([]byte, error)
	cloudSync   *syncer.CloudSync
	pcSync      *pcsync.FolderWatcher
	thumbCache  *thumbs.ThumbCache
	streamCache *engine.StreamChunkCache
	thumbSync   func(ctx context.Context, drive, nodeID string, thumb []byte)
	syncPullFn  func(ctx context.Context) (tg.VFSPullResult, error)
	mountMgr    *mount.Manager
	channelMgr  *tg.ChannelManager
	hub         *WSHub
	httpSrv     *http.Server
	baseCtx     context.Context
	baseCancel  context.CancelFunc
	netOffline      atomic.Bool
	pauseGate       *transferPauseGate
	ramPurger       *ramPurger
	transfersMu     sync.Mutex
	activeTransfers map[string]context.CancelFunc
}

// NewServer constructs a configured loopback API server with auth and CORS middleware.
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
		version:     deps.Version,
		token:       deps.Token,
		paths:       deps.Paths,
		cfg:         deps.Config,
		normalDB:    deps.NormalDB,
		localDB:     localDB,
		ownsLocalDB: ownsLocalDB,
		vaultDB:     deps.VaultDB,
		vaultHolder: deps.VaultHolder,
		secrets:     deps.Secrets,
		authMgr:     deps.AuthMgr,
		qrMgr:       deps.QRMgr,
		botMgr:      deps.BotMgr,
		blobFetcher: deps.BlobFetcher,
		commitVol:   deps.CommitVol,
		deleteMsgs:  deps.DeleteMessages,
		postOpsEv:   deps.PostOpsEvent,
		vaultKeyFn:  deps.VaultKeyFn,
		cloudSync:   deps.CloudSync,
		pcSync:      deps.PCSync,
		thumbCache:  deps.ThumbCache,
		streamCache: engine.NewStreamChunkCache(engine.DefaultStreamCacheBytes),
		thumbSync:   deps.ThumbSync,
		syncPullFn:  deps.SyncPullFn,
		mountMgr:    deps.MountMgr,
		channelMgr:  deps.ChannelMgr,
		hub:         NewWSHub(),
		pauseGate:   newTransferPauseGate(),
		ramPurger:   newRAMPurger(purgeIdlePackCache),
		baseCtx:     baseCtx,
		baseCancel:  baseCancel,
	}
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
	mux.HandleFunc("POST /api/v1/transfers/pause-all", s.handlePauseAllTransfers)
	mux.HandleFunc("POST /api/v1/transfers/resume-all", s.handleResumeAllTransfers)
	mux.HandleFunc("POST /api/v1/transfers/download", s.handleDownloadToDisk)
	mux.HandleFunc("POST /api/v1/transfers/download-batch", s.handleDownloadBatch)
	mux.HandleFunc("GET /api/v1/transfers/download-batch-zip", s.handleDownloadBatchZip)

	mux.HandleFunc("GET /api/v1/vault/status", s.handleVaultStatus)
	mux.HandleFunc("POST /api/v1/vault/setup", s.handleVaultSetup)
	mux.HandleFunc("POST /api/v1/vault/unlock", s.handleVaultUnlock)
	mux.HandleFunc("POST /api/v1/vault/lock", s.handleVaultLock)
	mux.HandleFunc("POST /api/v1/vault/change-password", s.handleVaultChangePassword)

	mux.HandleFunc("POST /api/v1/config/export", s.handleConfigExport)
	mux.HandleFunc("POST /api/v1/config/import", s.handleConfigImport)
	mux.HandleFunc("GET /api/v1/mount/status", s.handleMountStatus)
	mux.HandleFunc("POST /api/v1/mount/enable", s.handleMountEnable)
	mux.HandleFunc("POST /api/v1/mount/disable", s.handleMountDisable)
	mux.HandleFunc("GET /api/v1/storage/channels", s.handleListStorageChannels)
	mux.HandleFunc("POST /api/v1/storage/select", s.handleSelectStorageChannel)
	mux.HandleFunc("POST /api/v1/storage/create", s.handleCreateStorageChannel)
	mux.HandleFunc("POST /api/v1/storage/reset-cache", s.handleResetStorageCache)
	mux.HandleFunc("GET /api/v1/storage/verify", s.handleVerifyStorageChannel)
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
	mux.HandleFunc("POST /api/v1/nodes/folder", s.handleCreateFolder)
	mux.HandleFunc("PATCH /api/v1/nodes/{id}", s.handlePatchNode)
	mux.HandleFunc("POST /api/v1/nodes/trash", s.handleTrashNodes)
	mux.HandleFunc("POST /api/v1/nodes/restore", s.handleRestoreNodes)
	mux.HandleFunc("POST /api/v1/nodes/copy", s.handleCopyNodes)
	mux.HandleFunc("POST /api/v1/nodes/delete", s.handleDeleteNodes)

	mux.HandleFunc("GET /ws", s.hub.ServeWS)

	apiHandler := LoopbackCORSMiddleware(AuthMiddleware(s.token, OfflineGuardMiddleware(s.IsOffline, mux)))
	handler := wrapStaticHandler(deps.UIDir, apiHandler)
	s.httpSrv = &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}
	return s, nil
}

// SetNetworkOffline updates the live MTProto connectivity flag used by OfflineGuardMiddleware.
func (s *Server) SetNetworkOffline(offline bool) {
	s.netOffline.Store(offline)
}

// IsOffline reports whether either manual OfflineMode or network disconnection is active.
func (s *Server) IsOffline() bool {
	if s.netOffline.Load() {
		return true
	}
	s.cfgMu.RLock()
	manual := s.cfg.OfflineMode
	s.cfgMu.RUnlock()
	return manual
}

// Hub returns the server's WebSocket event hub.
func (s *Server) Hub() *WSHub {
	return s.hub
}

// NormalDB returns the Normal Drive SQLite handle.
func (s *Server) NormalDB() *vfs.NormalDB {
	return s.normalDB
}

func (s *Server) localStateDB() *sql.DB {
	if s == nil || s.localDB == nil {
		return nil
	}
	return s.localDB.DB()
}

// Start binds strictly to 127.0.0.1:<port> and starts serving in a goroutine.
func (s *Server) Start(port int) (net.Addr, error) {
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	ln, err := net.Listen("tcp4", addr)
	if err != nil {
		return nil, fmt.Errorf("api.server.start: listen %s: %w", addr, err)
	}
	if s.baseCtx != nil {
		capMB := 256
		if s.cfg.RAMCapMB > 0 {
			capMB = s.cfg.RAMCapMB
		}
		s.startRAMTelemetryTicker(s.baseCtx, capMB)
		go s.ramPurger.StartIdleLoop(s.baseCtx.Done())
	}
	go func() {
		_ = s.httpSrv.Serve(ln)
	}()
	return ln.Addr(), nil
}
