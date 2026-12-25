import { Suspense, lazy, useCallback, useEffect, useRef, useState } from 'react';
import { apiRequest, registerEngineReconnect } from './lib/api';
import { useKeyboardInset } from './hooks/useKeyboardInset';
import { useDesktopShortcuts } from './hooks/useDesktopShortcuts';
import { connectAndroidEngine, reconnectAndroidEngine } from './lib/androidBridge';
import { bindAndroidBackNavigation } from './lib/androidBackNav';
import { extractImageThumbWebP, extractVideoThumbWebP } from './lib/clientThumb';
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
  const newFolderOpenRef = useRef(false);
  useEffect(() => {
    registerEngineReconnect(reconnectAndroidEngine);
    const unbindBack = bindAndroidBackNavigation({
      closeLocalModals: () => (newFolderOpenRef.current ? (setNewFolderOpen(false), true) : false),
    });
    const onVisibility = () => { if (document.visibilityState === 'visible') void reconnectAndroidEngine(); };
    const onSessionExpired = () => { useUiStore.getState().setChannelModalOpen(false); setAuthState('unauthenticated'); };
    document.addEventListener('visibilitychange', onVisibility);
    window.addEventListener('aerodrive:session-expired', onSessionExpired);
    return () => { unbindBack(); document.removeEventListener('visibilitychange', onVisibility); window.removeEventListener('aerodrive:session-expired', onSessionExpired); };
  }, []);
  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const folderInputRef = useRef<HTMLInputElement | null>(null);
  const [authState, setAuthState] = useState<'checking' | 'unauthenticated' | 'authenticated'>('checking');
  const [newFolderOpen, setNewFolderOpen] = useState(false);
  newFolderOpenRef.current = newFolderOpen;

  const activeView = useUiStore((s) => s.activeView);
  const pendingFiles = useUiStore((s) => s.pendingFiles);
  const openUploadModal = useUiStore((s) => s.openUploadModal);
  const closeUploadModal = useUiStore((s) => s.closeUploadModal);
  const setChannelModalOpen = useUiStore((s) => s.setChannelModalOpen);
  const toast = useUiStore((s) => s.toast);
  const showToast = useUiStore((s) => s.showToast);

  const drive = useDriveStore((s) => s.drive);
  const parentId = useDriveStore((s) => s.parentId);
  const fetchNodes = useDriveStore((s) => s.fetchNodes);
  const fetchStats = useDriveStore((s) => s.fetchStats);
  const vaultUnlocked = useVaultStore((s) => s.unlocked);
  const markFilePickerOpened = useVaultStore((s) => s.markFilePickerOpened);
  const markFilePickerClosed = useVaultStore((s) => s.markFilePickerClosed);

  const hydrateSession = useCallback(async () => {
    try {
      const cfg = await apiRequest<AppConfigDTO>('/api/v1/config');
      useUiStore.getState().setTheme(cfg.theme);
      useUiStore.getState().setOffline(cfg.offline_mode);
      useTransferStore.getState().setRamCapMB(cfg.ram_cap_mb);
      useVaultStore.getState().setLockOnBlur(cfg.vault_lock_on_blur);
      useVaultStore.getState().setAutoLockSec(Math.max(0, cfg.vault_auto_lock_minutes * 60));
    } catch { /* best-effort */ }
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

    return () => {
      cancelled = true;
      unbind();
      disconnectWebSocket();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const triggerUploadPicker = useCallback(() => {
    markFilePickerOpened();
    window.addEventListener('focus', () => markFilePickerClosed(), { once: true });
    fileInputRef.current?.click();
  }, [markFilePickerOpened, markFilePickerClosed]);

  const activeTransferCount = useTransferStore((s) =>
    Object.values(s.jobs).filter((j) => j.status === 'running' || j.status === 'queued').length
  );

  useEffect(() => {
    const cap = (window as unknown as { Capacitor?: { Plugins?: { EngineBridge?: { setTransferActive?: (opts: { active: boolean }) => Promise<void> } } } }).Capacitor?.Plugins?.EngineBridge;
    if (cap?.setTransferActive) {
      void cap.setTransferActive({ active: activeTransferCount > 0 }).catch(() => undefined);
    }
  }, [activeTransferCount]);

  useEffect(() => {
    const cap = (window as unknown as { Capacitor?: { Plugins?: { EngineBridge?: { setSecureScreen?: (opts: { enabled: boolean }) => Promise<void> } } } }).Capacitor?.Plugins?.EngineBridge;
    if (cap?.setSecureScreen) {
      void cap.setSecureScreen({ enabled: drive === 'vault' || activeView === 'vault' }).catch(() => undefined);
    }
  }, [drive, activeView]);

  const triggerFolderPicker = useCallback(() => {
    const wailsPick = (window as unknown as { go?: { main?: { DesktopBridge?: { PickFolder?: () => Promise<string> } } } }).go?.main?.DesktopBridge?.PickFolder;
    if (typeof wailsPick === 'function') {
      markFilePickerOpened();
      void wailsPick().then((dirPath) => {
        if (!dirPath) return;
        return apiRequest<{ queued_files?: number }>('/api/v1/transfers/upload-local-dir', {
          method: 'POST',
          body: JSON.stringify({ drive, parent_id: parentId, dir_path: dirPath }),
        }).then((res) => { showToast(`Uploading ${res.queued_files ?? 0} files from folder`); void fetchNodes(); });
      }).catch((err) => showToast(err instanceof Error ? err.message : 'Folder upload failed'))
        .finally(() => markFilePickerClosed());
      return;
    }
    markFilePickerOpened();
    window.addEventListener('focus', () => markFilePickerClosed(), { once: true });
    folderInputRef.current?.click();
  }, [drive, parentId, showToast, fetchNodes, markFilePickerOpened, markFilePickerClosed]);

  useDesktopShortcuts({
    onUpload: triggerUploadPicker,
    onNewFolder: () => setNewFolderOpen(true),
  });

  const submitCreateFolder = async (name: string, color = '') => {
    await apiRequest('/api/v1/nodes/folder', {
      method: 'POST',
      body: JSON.stringify({ drive, parent_id: parentId, name, color }),
    });
    await fetchNodes();
    showToast(`Created "${name}"`);
  };

  const handleConfirmUpload = async (mode: 'individual' | 'zip_folder', overrideFiles?: File[]) => {
    const files = overrideFiles ? [...overrideFiles] : [...pendingFiles];
    if (!overrideFiles) closeUploadModal();
    if (mode === 'zip_folder' && files.length > 1) {
      const jobId = `zip-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
      const bundleName = `Bundle_${files.length}_files.zip`;
      useTransferStore.getState().addJob({ id: jobId, name: bundleName, drive, direction: 'upload', bytes_done: 0, bytes_total: files.reduce((a, f) => a + f.size, 0), speed_bps: 0, parts_done: 0, parts_total: 1, status: 'running' });
      try {
        const form = new FormData();
        files.forEach((f) => form.append('file', f, f.name));
        await apiRequest(`/api/v1/transfers/upload-zip?${new URLSearchParams({ drive, parent_id: parentId, bundle_name: bundleName, client_job_id: jobId }).toString()}`, { method: 'POST', body: form });
        useTransferStore.getState().updateJobStatus(jobId, 'completed');
      } catch (err) {
        const msg = err instanceof Error ? err.message : 'Bundle upload failed';
        useTransferStore.getState().updateJobStatus(jobId, 'failed', msg);
        showToast(msg);
      }
      await Promise.all([fetchNodes(), fetchStats()]);
      return;
    }
    const apiMode = mode === 'zip_folder' ? 'zip' : 'individual';
    const folderCache = new Map<string, string>();
    const ensureSubfolders = async (relPath: string): Promise<string> => {
      const parts = relPath.split('/').filter(Boolean);
      if (parts.length <= 1) return parentId;
      let curParent = parentId;
      let acc = '';
      for (let i = 0; i < parts.length - 1; i++) {
        acc = acc ? `${acc}/${parts[i]}` : parts[i];
        const cached = folderCache.get(acc);
        if (cached) {
          curParent = cached;
          continue;
        }
        try {
          const created = await apiRequest<{ id: string }>('/api/v1/nodes/folder', {
            method: 'POST',
            body: JSON.stringify({ drive, parent_id: curParent, name: parts[i] }),
          });
          if (created?.id) {
            folderCache.set(acc, created.id);
            curParent = created.id;
          }
        } catch {
          break;
        }
      }
      return curParent;
    };
    for (const file of files) {
      const rel = (file as File & { webkitRelativePath?: string }).webkitRelativePath ?? '';
      const targetParentId = rel.includes('/') ? await ensureSubfolders(rel) : parentId;
      const jobId = `up-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
      useTransferStore.getState().addJob({
        id: jobId, name: file.name, drive, direction: 'upload',
        bytes_done: 0, bytes_total: file.size, speed_bps: 0,
        parts_done: 0, parts_total: 1, status: 'running',
      });
      try {
        const form = new FormData();
        const isVideo =
          file.type.startsWith('video/') || /\.(mp4|mkv|mov|webm|avi)$/i.test(file.name);
        const isImage =
          file.type.startsWith('image/') || /\.(jpe?g|png|webp|gif|bmp|avif)$/i.test(file.name);
        if (isVideo) {
          const thumb = await extractVideoThumbWebP(file).catch(() => null);
          if (thumb) form.append('thumb_webp', thumb, 'thumb.webp');
        } else if (isImage) {
          const thumb = await extractImageThumbWebP(file).catch(() => null);
          if (thumb) form.append('thumb_webp', thumb, 'thumb.webp');
        }
        form.append('file', file, file.name);
        const qs = new URLSearchParams({
          drive, parent_id: targetParentId, mode: apiMode, name: file.name, size_bytes: String(file.size), job_id: jobId, client_job_id: jobId,
        });
        const res = await apiRequest<{ deduped?: boolean }>(`/api/v1/transfers/upload?${qs.toString()}`, {
          method: 'POST',
          body: form,
        });
        useTransferStore.getState().updateJobStatus(jobId, res.deduped ? 'deduped' : 'completed');
      } catch (err) {
        const msg = err instanceof Error ? err.message : `Upload failed: ${file.name}`;
        useTransferStore.getState().updateJobStatus(jobId, 'failed', msg);
        showToast(msg);
      }
    }
    await Promise.all([fetchNodes(), fetchStats()]);
  };

  if (authState === 'checking') {
    return (
      <div className="min-h-screen bg-canvas flex items-center justify-center text-xs text-ink-2">
        Connecting to AeroDrive...
      </div>
    );
  }

  if (authState === 'unauthenticated') {
    return (
      <Suspense
        fallback={
          <div className="min-h-screen bg-canvas flex items-center justify-center text-xs text-ink-2">
            Loading login...
          </div>
        }
      >
        <LoginScreen onAuthenticated={handleAuthenticated} />
      </Suspense>
    );
  }

  const showVaultGate = activeView === 'vault' && !vaultUnlocked;

  return (
    <div className="h-[100dvh] w-screen overflow-hidden flex bg-canvas text-ink safe-x">
      <input ref={fileInputRef} type="file" multiple className="hidden" onChange={(e) => { markFilePickerClosed(); const list = Array.from(e.target.files ?? []); if (list.length === 1) void handleConfirmUpload('individual', list); else if (list.length > 1) openUploadModal(list); e.target.value = ''; }} />
      <input ref={folderInputRef} type="file" multiple {...({ webkitdirectory: '', directory: '' } as Record<string, string>)} className="hidden" onChange={(e) => { markFilePickerClosed(); const list = Array.from(e.target.files ?? []); if (list.length > 0) openUploadModal(list); e.target.value = ''; }} />

      <Sidebar onTriggerUpload={triggerUploadPicker} onTriggerFolderUpload={triggerFolderPicker} />

      <main className="flex-1 flex flex-col min-w-0 min-h-0">
        <TopCommandBar onCreateFolder={() => setNewFolderOpen(true)} />
        <CloudMismatchBanner />
        {activeView === 'vault' && <VaultTopBanner />}

        <Suspense
          fallback={
            <div className="flex-1 flex items-center justify-center text-xs text-ink-muted">
              Loading view...
            </div>
          }
        >
          {activeView === 'settings' ? (
            <SettingsView />
          ) : activeView === 'trash' ? (
            <TrashAndRepackView />
          ) : activeView === 'transfers' ? (
            <TransferDrawer compact />
          ) : showVaultGate ? (
            <VaultUnlockGate />
          ) : (
            <VirtualFileGrid />
          )}
        </Suspense>
      </main>

      <TransferDrawer />
      <MobileTransferBanner />
      <MobileBottomNav />
      {(activeView === 'drive' || (activeView === 'vault' && vaultUnlocked)) && (
        <MobileUploadFab
          onUploadFiles={triggerUploadPicker}
          onUploadFolder={triggerFolderPicker}
          onNewFolder={() => setNewFolderOpen(true)}
        />
      )}

      <AppModals
        newFolderOpen={newFolderOpen}
        onCloseNewFolder={() => setNewFolderOpen(false)}
        onCreateFolder={submitCreateFolder}
        onConfirmUpload={handleConfirmUpload}
      />

      {toast && (
        <div className="fixed bottom-16 md:bottom-5 left-1/2 -translate-x-1/2 z-50 px-4 py-2 rounded-full bg-elevated border border-[var(--border-strong)] text-xs font-medium text-ink shadow-xl aero-enter">
          {toast}
        </div>
      )}
    </div>
  );
}
