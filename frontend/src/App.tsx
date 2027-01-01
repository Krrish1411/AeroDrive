import { Suspense, lazy, useCallback, useEffect, useRef, useState } from 'react';
import { UploadCloud } from 'lucide-react';
import { AeroToaster } from './components/ui/AeroToaster';
import { TooltipProvider } from './components/ui/tooltip';
import { apiRequest, registerEngineReconnect } from './lib/api';
import { useKeyboardInset } from './hooks/useKeyboardInset';
import { useVaultAutoLock } from './hooks/useVaultAutoLock';
import { useDesktopShortcuts } from './hooks/useDesktopShortcuts';
import { useNativeFileDrop, isExternalFileDrag } from './hooks/useNativeFileDrop';
import { connectAndroidEngine, reconnectAndroidEngine } from './lib/androidBridge';
import { SafTransfer } from './lib/download';
import { runLocalDirsUpload } from './lib/localDirUpload';
import { isAndroidNative } from './lib/platform';
import { bindAndroidBackNavigation } from './lib/androidBackNav';
import { runUploadBatch } from './lib/uploadRunner';
import { connectWebSocket, disconnectWebSocket } from './lib/ws';
import { bindVaultBlurAutoLock, useVaultStore } from './stores/useVaultStore';
import { useDriveStore } from './stores/useDriveStore';
import { useTransferStore } from './stores/useTransferStore';
import { useUiStore } from './stores/useUiStore';
import { runBootNoticeAndUpdateCheck } from './lib/bootChecks';
import type { AppConfigDTO, AuthStatusDTO, ConflictDTO } from './lib/types';
import { Sidebar } from './layout/Sidebar';
import { TopCommandBar } from './layout/TopCommandBar';
import { MobileBottomNav } from './layout/MobileBottomNav';
import { MobileTransferBanner } from './layout/MobileTransferBanner';
import { MobileUploadFab } from './layout/MobileUploadFab';
import { CloudMismatchBanner } from './layout/CloudMismatchBanner';
import { AppModals } from './layout/AppModals';
import { VirtualFileGrid } from './features/drive/VirtualFileGrid';
import { TransferDrawer } from './features/transfers/TransferDrawer';
import { VaultTopBanner } from './features/vault/VaultTopBanner';
import { VaultUnlockGate } from './features/vault/VaultUnlockGate';

const LoginScreen = lazy(() => import('./features/onboarding/LoginScreen').then((m) => ({ default: m.LoginScreen })));
const SettingsView = lazy(() => import('./features/settings/SettingsView'));
const TrashAndRepackView = lazy(() => import('./features/trash/TrashAndRepackView'));

export default function App() {
  useKeyboardInset();
  useVaultAutoLock();
  const newFolderOpenRef = useRef(false);
  const authStateRef = useRef<'checking' | 'unauthenticated' | 'authenticated'>('checking');
  const lastResumePullRef = useRef(0);
  useEffect(() => {
    registerEngineReconnect(reconnectAndroidEngine);
    const unbindBack = bindAndroidBackNavigation({
      closeLocalModals: () => (newFolderOpenRef.current ? (setNewFolderOpen(false), true) : false),
    });
    const triggerResumePull = () => {
      if (authStateRef.current !== 'authenticated') return;
      if (Date.now() - lastResumePullRef.current > 30000) {
        lastResumePullRef.current = Date.now();
        void apiRequest<{ restored_nodes?: number; vault_restored?: boolean; pulled?: boolean }>('/api/v1/sync/pull', { method: 'POST' })
          .then((res) => {
            const changed = Boolean(res?.pulled) || (res?.restored_nodes ?? 0) > 0 || Boolean(res?.vault_restored);
            if (changed || useDriveStore.getState().items.length === 0) void useDriveStore.getState().fetchNodes();
          })
          .catch(() => undefined);
      }
    };
    let blurPurgeTimer: number | null = null;
    const purgeRAM = () => { void apiRequest('/api/v1/system/purge-ram', { method: 'POST' }).catch(() => undefined); };
    const onVisibility = () => {
      if (document.visibilityState === 'visible') {
        if (blurPurgeTimer !== null) { window.clearTimeout(blurPurgeTimer); blurPurgeTimer = null; }
        void reconnectAndroidEngine();
        triggerResumePull();
      } else { purgeRAM(); }
    };
    const onWindowBlur = () => {
      if (blurPurgeTimer !== null) window.clearTimeout(blurPurgeTimer);
      blurPurgeTimer = window.setTimeout(() => { blurPurgeTimer = null; purgeRAM(); }, 2000);
    };
    const onSessionExpired = () => { useUiStore.getState().setChannelModalOpen(false); setAuthState('unauthenticated'); };
    document.addEventListener('visibilitychange', onVisibility);
    window.addEventListener('blur', onWindowBlur);
    window.addEventListener('aerodrive:session-expired', onSessionExpired);
    return () => { if (blurPurgeTimer !== null) window.clearTimeout(blurPurgeTimer); unbindBack(); document.removeEventListener('visibilitychange', onVisibility); window.removeEventListener('blur', onWindowBlur); window.removeEventListener('aerodrive:session-expired', onSessionExpired); };
  }, []);
  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const folderInputRef = useRef<HTMLInputElement | null>(null);
  const pickerFallbackTimerRef = useRef<number | null>(null);
  const [authState, setAuthState] = useState<'checking' | 'unauthenticated' | 'authenticated'>('checking');
  const [newFolderOpen, setNewFolderOpen] = useState(false);
  newFolderOpenRef.current = newFolderOpen;
  authStateRef.current = authState;

  const activeView = useUiStore((s) => s.activeView);
  const playerNode = useUiStore((s) => s.playerNode);
  const transfersPanelOpen = useUiStore((s) => s.transfersPanelOpen);
  const pendingFiles = useUiStore((s) => s.pendingFiles);
  const pendingLocalDir = useUiStore((s) => s.pendingLocalDir);
  const pendingLocalDirs = useUiStore((s) => s.pendingLocalDirs);
  const pendingLooseFiles = useUiStore((s) => s.pendingLooseFiles);
  const openUploadModal = useUiStore((s) => s.openUploadModal);
  const openLocalDirUploadModal = useUiStore((s) => s.openLocalDirUploadModal);
  const openLocalDirsUploadModal = useUiStore((s) => s.openLocalDirsUploadModal);
  const closeUploadModal = useUiStore((s) => s.closeUploadModal);
  const setChannelModalOpen = useUiStore((s) => s.setChannelModalOpen);
  const showToast = useUiStore((s) => s.showToast);

  const drive = useDriveStore((s) => s.drive);
  const parentId = useDriveStore((s) => s.parentId);
  const selectedCount = useDriveStore((s) => s.selectedIds.length);
  const fetchNodes = useDriveStore((s) => s.fetchNodes);
  const fetchStats = useDriveStore((s) => s.fetchStats);
  const vaultUnlocked = useVaultStore((s) => s.unlocked);
  const markFilePickerOpened = useVaultStore((s) => s.markFilePickerOpened);
  const markFilePickerClosed = useVaultStore((s) => s.markFilePickerClosed);

  const hydrateSession = useCallback(async () => {
    try {
      const cfg = await apiRequest<AppConfigDTO>('/api/v1/config');
      useUiStore.getState().setTheme(cfg.theme);
      if (cfg.accent_color) useUiStore.getState().setAccentColor(cfg.accent_color);
      if (cfg.custom_shortcuts) useUiStore.getState().setCustomShortcuts(cfg.custom_shortcuts);
      if (cfg.default_view === 'grid' || cfg.default_view === 'list') useDriveStore.getState().setViewMode(cfg.default_view);
      useUiStore.getState().setOffline(cfg.offline_mode);
      useTransferStore.getState().setRamCapMB(cfg.ram_cap_mb);
      useVaultStore.getState().setLockOnBlur(cfg.vault_lock_on_blur);
      useVaultStore.getState().setAutoLockSec(Math.max(0, cfg.vault_auto_lock_minutes * 60));
    } catch { /* best-effort */ }
    apiRequest<{ initialized: boolean; unlocked: boolean }>('/api/v1/vault/status')
      .then((vst) => { useVaultStore.getState().markInitialized(Boolean(vst.initialized)); })
      .catch(() => undefined);
    try {
      const res = await apiRequest<{ conflicts: ConflictDTO[] }>('/api/v1/sync/conflicts');
      for (const cf of res.conflicts ?? []) useUiStore.getState().addConflict(cf);
    } catch { /* offline or unconfigured */ }
    await Promise.all([fetchNodes(), fetchStats()]);
    apiRequest<{ active_channel_id: number }>('/api/v1/storage/channels?local=true')
      .then((res) => {
        if (!res.active_channel_id) { setChannelModalOpen(true); return; }
        void apiRequest('/api/v1/sync/pull', { method: 'POST' })
          .then(() => Promise.all([fetchNodes(), fetchStats()]))
          .catch(() => undefined);
      })
      .catch(() => undefined);
    runBootNoticeAndUpdateCheck();
  }, [fetchNodes, fetchStats, setChannelModalOpen]);

  const handleAuthenticated = useCallback(() => {
    setAuthState('authenticated');
    void hydrateSession();
  }, [hydrateSession]);

  useEffect(() => {
    const unbind = bindVaultBlurAutoLock();
    let cancelled = false;
    void (async () => {
      await connectAndroidEngine();
      if (cancelled) return;
      connectWebSocket();
      try {
        const st = await apiRequest<AuthStatusDTO>('/api/v1/auth/status');
        if (cancelled) return;
        if (st.logged_in) { setAuthState('authenticated'); void hydrateSession(); } else { setAuthState('unauthenticated'); }
      } catch { if (!cancelled) setAuthState('unauthenticated'); }
    })();
    return () => { cancelled = true; unbind(); disconnectWebSocket(); };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const closePickerSafely = useCallback(() => {
    if (pickerFallbackTimerRef.current !== null) { window.clearTimeout(pickerFallbackTimerRef.current); pickerFallbackTimerRef.current = null; }
    markFilePickerClosed();
  }, [markFilePickerClosed]);

  const triggerUploadPicker = useCallback(() => {
    markFilePickerOpened();
    if (pickerFallbackTimerRef.current !== null) window.clearTimeout(pickerFallbackTimerRef.current);
    pickerFallbackTimerRef.current = window.setTimeout(closePickerSafely, 45_000);
    window.addEventListener('focus', closePickerSafely, { once: true });
    fileInputRef.current?.click();
  }, [markFilePickerOpened, closePickerSafely]);

  const activeTransferCount = useTransferStore((s) =>
    s.jobs.reduce((acc, j) => acc + (j.status === 'running' || j.status === 'queued' || j.status === 'paused' ? 1 : 0), 0)
  );
  const activeVaultTransferCount = useTransferStore((s) =>
    s.jobs.reduce((acc, j) => acc + (j.drive === 'vault' && (j.status === 'running' || j.status === 'queued') ? 1 : 0), 0)
  );
  const pendingVaultLock = useVaultStore((s) => s.pendingLockAfterTransfers);
  useEffect(() => {
    if (pendingVaultLock && vaultUnlocked && activeVaultTransferCount === 0) void useVaultStore.getState().lockNow(true);
  }, [pendingVaultLock, vaultUnlocked, activeVaultTransferCount]);

  useEffect(() => {
    const cap = (window as unknown as { Capacitor?: { Plugins?: { EngineBridge?: { setTransferActive?: (opts: { active: boolean }) => Promise<void> } } } }).Capacitor?.Plugins?.EngineBridge;
    if (cap?.setTransferActive) void cap.setTransferActive({ active: activeTransferCount > 0 }).catch(() => undefined);
  }, [activeTransferCount]);
  useEffect(() => {
    const cap = (window as unknown as { Capacitor?: { Plugins?: { EngineBridge?: { setSecureScreen?: (opts: { enabled: boolean }) => Promise<void> } } } }).Capacitor?.Plugins?.EngineBridge;
    if (cap?.setSecureScreen) void cap.setSecureScreen({ enabled: drive === 'vault' || activeView === 'vault' }).catch(() => undefined);
  }, [drive, activeView]);

  const triggerFolderPicker = useCallback(() => {
    if (isAndroidNative()) {
      markFilePickerOpened();
      void SafTransfer.pickFolderWithSummary()
        .then((res) => { if (res?.treeUri) openLocalDirUploadModal({ path: res.treeUri, name: res.name, fileCount: res.fileCount, totalBytes: res.totalBytes }); })
        .catch((err) => { const m = err instanceof Error ? err.message : ''; if (!/cancel/i.test(m)) showToast(m || 'Folder pick failed'); })
        .finally(() => closePickerSafely());
      return;
    }
    const wailsPick = (window as unknown as { go?: { main?: { DesktopBridge?: { PickFolder?: () => Promise<string> } } } }).go?.main?.DesktopBridge?.PickFolder;
    if (typeof wailsPick === 'function') {
      markFilePickerOpened();
      void wailsPick().then((dirPath) => {
        if (!dirPath) return;
        return apiRequest<{ name: string; file_count: number; total_bytes: number }>('/api/v1/transfers/inspect-local-dir', { method: 'POST', body: JSON.stringify({ dir_path: dirPath }) })
          .then((res) => openLocalDirUploadModal({ path: dirPath, name: res.name, fileCount: res.file_count, totalBytes: res.total_bytes }));
      }).catch((err) => showToast(err instanceof Error ? err.message : 'Folder inspect failed')).finally(() => closePickerSafely());
      return;
    }
    markFilePickerOpened();
    if (pickerFallbackTimerRef.current !== null) window.clearTimeout(pickerFallbackTimerRef.current);
    pickerFallbackTimerRef.current = window.setTimeout(closePickerSafely, 45_000);
    window.addEventListener('focus', closePickerSafely, { once: true });
    folderInputRef.current?.click();
  }, [openLocalDirUploadModal, showToast, markFilePickerOpened, closePickerSafely]);

  useDesktopShortcuts({ onUpload: triggerUploadPicker, onNewFolder: () => setNewFolderOpen(true) });

  const submitCreateFolder = async (name: string, color = '') => {
    await apiRequest('/api/v1/nodes/folder', { method: 'POST', body: JSON.stringify({ drive, parent_id: parentId, name, color }) });
    await fetchNodes(); showToast(`Created "${name}"`);
  };

  const handleConfirmUpload = async (mode: 'individual' | 'zip_folder', overrideFiles?: File[]) => {
    const dirs = pendingLocalDirs.length > 0 ? pendingLocalDirs : pendingLocalDir ? [pendingLocalDir] : [];
    if (!overrideFiles && dirs.length > 0) {
      const loose = [...pendingLooseFiles];
      closeUploadModal();
      try {
        await runLocalDirsUpload(dirs, loose, drive, parentId, mode, showToast);
        await Promise.all([fetchNodes(), fetchStats()]);
      } catch (err) { showToast(err instanceof Error ? err.message : 'Folder upload failed'); }
      return;
    }
    const files = overrideFiles ? [...overrideFiles] : [...pendingFiles];
    if (!overrideFiles) closeUploadModal();
    await runUploadBatch({ mode, files, drive, parentId, showToast, refreshAfter: async () => { await Promise.all([fetchNodes(), fetchStats()]); } });
  };

  const canDrop = !playerNode && (activeView === 'drive' || (activeView === 'vault' && vaultUnlocked));
  const fileDropActive = useNativeFileDrop({ drive, parentId, canDrop: authState === 'authenticated' && canDrop, showToast, refreshAfter: () => { void fetchNodes(); }, onDropFolder: openLocalDirUploadModal, onDropFolders: openLocalDirsUploadModal });
  if (authState === 'checking') return <div className="min-h-screen bg-canvas flex items-center justify-center text-xs text-ink-2">Connecting to AeroDrive...</div>;
  if (authState === 'unauthenticated') return <Suspense fallback={<div className="min-h-screen bg-canvas flex items-center justify-center text-xs text-ink-2">Loading login...</div>}><LoginScreen onAuthenticated={handleAuthenticated} /></Suspense>;
  const showVaultGate = activeView === 'vault' && !vaultUnlocked;

  return (
    <TooltipProvider>
    <div
      className="h-[100dvh] w-full overflow-hidden flex bg-canvas text-ink safe-x"
      style={{ '--wails-drop-target': canDrop ? 'drop' : 'none' } as React.CSSProperties}
      onDrop={(e) => { if (!canDrop || !isExternalFileDrag(e.dataTransfer)) return; e.preventDefault(); const d = Array.from(e.dataTransfer.files ?? []); if (d.length === 1) void handleConfirmUpload('individual', d); else if (d.length > 1) openUploadModal(d); }}
    >
      <input ref={fileInputRef} type="file" multiple className="hidden" onChange={(e) => { markFilePickerClosed(); const list = Array.from(e.target.files ?? []); if (list.length === 1) void handleConfirmUpload('individual', list); else if (list.length > 1) openUploadModal(list); e.target.value = ''; }} />
      <input ref={folderInputRef} type="file" multiple {...({ webkitdirectory: '', directory: '' } as Record<string, string>)} className="hidden" onChange={(e) => { markFilePickerClosed(); const list = Array.from(e.target.files ?? []); if (list.length > 0) openUploadModal(list, true); e.target.value = ''; }} />

      <Sidebar onTriggerUpload={triggerUploadPicker} onTriggerFolderUpload={triggerFolderPicker} />

      <main className="flex-1 flex flex-col min-w-0 min-h-0 relative">
        {fileDropActive && (
          <div className="fixed inset-0 z-50 pointer-events-none p-4 sm:p-6 bg-canvas/55 backdrop-blur-[2px] flex items-center justify-center aero-backdrop-in">
            <div className="w-full h-full rounded-2xl border-2 border-dashed border-drive bg-drive/10 flex flex-col items-center justify-center gap-3 shadow-2xl aero-modal-pop">
              <div className="w-14 h-14 rounded-2xl bg-surface/95 border border-[var(--accent-drive-border)] flex items-center justify-center text-drive shadow-lg">
                <UploadCloud className="w-7 h-7" />
              </div>
              <p className="text-base font-semibold text-ink">Drop files or folders to upload</p>
              <p className="text-xs text-ink-2">Uploading to {drive === 'vault' ? 'Encrypted Vault' : 'AeroDrive'}</p>
            </div>
          </div>
        )}
        <TopCommandBar onCreateFolder={() => setNewFolderOpen(true)} />
        <CloudMismatchBanner />
        {activeView === 'vault' && <VaultTopBanner />}

        <div key={activeView} className="flex-1 flex flex-col min-h-0 aero-view-enter">
          <Suspense fallback={<div className="flex-1 flex items-center justify-center text-xs text-ink-muted">Loading view...</div>}>
            {activeView === 'settings' ? <SettingsView /> : activeView === 'trash' ? <TrashAndRepackView /> : activeView === 'transfers' ? <TransferDrawer compact /> : showVaultGate ? <VaultUnlockGate /> : <VirtualFileGrid onUploadFiles={triggerUploadPicker} onNewFolder={() => setNewFolderOpen(true)} />}
          </Suspense>
        </div>
      </main>
      {transfersPanelOpen ? <TransferDrawer panel /> : <TransferDrawer />}
      <MobileTransferBanner />
      <MobileBottomNav />
      {(activeView === 'drive' || (activeView === 'vault' && vaultUnlocked)) && selectedCount === 0 && (
        <MobileUploadFab onUploadFiles={triggerUploadPicker} onUploadFolder={triggerFolderPicker} onNewFolder={() => setNewFolderOpen(true)} />
      )}
      <AppModals newFolderOpen={newFolderOpen} onCloseNewFolder={() => setNewFolderOpen(false)} onCreateFolder={submitCreateFolder} onConfirmUpload={handleConfirmUpload} />
      <AeroToaster />
    </div>
    </TooltipProvider>
  );
}
