package api

import (
	"context"
	"database/sql"
	"net/http"
	"sync"
	"sync/atomic"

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
	Version             string
	Token               string
	UIDir               string
	Paths               config.Paths
	Config              config.AppConfig
	NormalDB            *vfs.NormalDB
	LocalDB             *vfs.LocalDB
	VaultDB             *vfs.VaultDB
	VaultHolder         *crypto.VaultKeyHolder
	Secrets             *secrets.Store
	AuthMgr             *tg.AuthManager
	QRMgr               *tg.QRLoginManager
	BotMgr              *tg.BotManager
	BlobFetcher         engine.BlobRangeFetcher
	CommitVol           engine.VolumeCommitFunc
	DeleteMessages      func(ctx context.Context, channelID int64, msgIDs []int) error
	PostOpsEvent        func(ctx context.Context, drive, text string) (int64, error)
	PostOpsEventWithKey func(ctx context.Context, drive string, ev tg.OpsEvent, vaultKey []byte) (int64, error)
	RebuildFromTG       func(ctx context.Context, db *sql.DB, drive string, vaultMK []byte) (vfs.RebuildReport, error)
	StartTGClient       func(ctx context.Context)
	ResetTGClient       func()
	SetTransferMode     func(mode config.TransferMode)
	VaultKeyFn          func() ([]byte, error)
	CloudSync           *syncer.CloudSync
	PCSync              *pcsync.FolderWatcher
	ThumbCache          *thumbs.ThumbCache
	ThumbSync           func(ctx context.Context, drive, nodeID string, thumb []byte)
	ThumbPrune          func(ctx context.Context, drive string, nodeIDs []string)
	VaultThumbWipe      func()
	VaultThumbFlush     func(ctx context.Context) error
	SyncPullFn          func(ctx context.Context) (tg.VFSPullResult, error)
	ListSnapshots       func(ctx context.Context, drive string) ([]tg.RemoteSnapshotInfo, error)
	RestoreSnapshot     func(ctx context.Context, drive string, msgID int64) (int, error)
	ProbeChannelFiles   func(ctx context.Context) (bool, bool, error)
	MountMgr            *mount.Manager
	ChannelMgr          *tg.ChannelManager
}

type tgDeps struct {
	authMgr           *tg.AuthManager
	qrMgr             *tg.QRLoginManager
	botMgr            *tg.BotManager
	blobFetcher       engine.BlobRangeFetcher
	commitVol         engine.VolumeCommitFunc
	deleteMsgs        func(ctx context.Context, channelID int64, msgIDs []int) error
	postOpsEv         func(ctx context.Context, drive, text string) (int64, error)
	postOpsEvKey      func(ctx context.Context, drive string, ev tg.OpsEvent, vaultKey []byte) (int64, error)
	rebuildFromTG     func(ctx context.Context, db *sql.DB, drive string, vaultMK []byte) (vfs.RebuildReport, error)
	startTGClient     func(ctx context.Context)
	resetTGClient     func()
	channelMgr        *tg.ChannelManager
	probeChannelFiles func(ctx context.Context) (bool, bool, error)
}

type vaultDeps struct {
	vaultDB         *vfs.VaultDB
	vaultHolder     *crypto.VaultKeyHolder
	vaultKeyFn      func() ([]byte, error)
	vaultThumbWipe  func()
	vaultThumbFlush func(ctx context.Context) error
	vaultEpoch      atomic.Uint64
	vaultSetupMu  sync.Mutex
	vaultStateMu  sync.Mutex
	vaultHeaderMu sync.Mutex
	vaultLockMu   sync.Mutex
	stagedVaultMu sync.Mutex
	stagedVault   *stagedVaultSetup
}

type syncDeps struct {
	cloudSync       *syncer.CloudSync
	pcSync          *pcsync.FolderWatcher
	pcSyncUploader  *pcsync.SyncUploader
	setTransferMode func(mode config.TransferMode)
	setMountPolicy  func(capMB int, showWarning bool)
	mountMgr        *mount.Manager
	syncPullFn      func(ctx context.Context) (tg.VFSPullResult, error)
	listSnapshots   func(ctx context.Context, drive string) ([]tg.RemoteSnapshotInfo, error)
	restoreSnapshot func(ctx context.Context, drive string, msgID int64) (int, error)
	thumbCache      *thumbs.ThumbCache
	streamCache     *engine.StreamChunkCache
	thumbSync       func(ctx context.Context, drive, nodeID string, thumb []byte)
	thumbPrune      func(ctx context.Context, drive string, nodeIDs []string)
}

type runtimeState struct {
	hub             *WSHub
	httpSrv         *http.Server
	baseCtx         context.Context
	baseCancel      context.CancelFunc
	shutdownTrigger func()
	boundPortVal    atomic.Int32
	authEpoch       atomic.Uint64
	bgWG            sync.WaitGroup
	pauseGate       *transferPauseGate
	ramPurger       *ramPurger
	netCheckMu      sync.Mutex
	transfersMu     sync.Mutex
	activeTransfers map[string]activeTransfer
	repackMu        sync.Mutex
	repackInFlight  map[string]struct{}
}
