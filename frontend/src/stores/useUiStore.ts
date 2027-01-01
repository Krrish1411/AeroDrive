import { create } from 'zustand';
import { toast as sonnerToast } from 'sonner';
import { applyAccentPalette } from '../lib/accentPalettes';
import type { AccentColor, ConflictDTO, DriveType, NodeDTO, ThemeMode, UpdateCheckDTO } from '../lib/types';

export interface ToastOptions {
  actionLabel?: string;
  onAction?: () => void;
  type?: 'info' | 'success' | 'error';
  duration?: number;
}

const activeToastTimers = new Map<string | number, number>();
let lastToastMeta: { msg: string; at: number } = { msg: '', at: 0 };

export type ActiveView = 'drive' | 'vault' | 'transfers' | 'trash' | 'settings';

export interface PendingLocalDir {
  path: string;
  name: string;
  fileCount: number;
  totalBytes: number;
}

interface UiState {
  activeView: ActiveView;
  theme: ThemeMode;
  accentColor: AccentColor;
  customShortcuts: Record<string, string>;
  transfersPanelOpen: boolean;
  offline: boolean;
  syncState: string;
  syncError: string | null;
  lastSyncAt: number | null;
  lastVfsMsgId: number | null;
  qrUri: string | null;
  playerNode: NodeDTO | null;
  playerDrive: DriveType | null;
  conflicts: ConflictDTO[];
  uploadModalOpen: boolean;
  pendingFiles: File[];
  pendingUploadIsFolder: boolean;
  pendingLocalDir: PendingLocalDir | null;
  pendingLocalDirs: PendingLocalDir[];
  pendingLooseFiles: string[];
  qrConfigOpen: boolean;
  vaultWizardOpen: boolean;
  noticeOpen: boolean;
  channelModalOpen: boolean;
  updateModalInfo: UpdateCheckDTO | null;
  sidebarCollapsed: boolean;
  transferWidgetOpen: boolean;
  transferWidgetMinimized: boolean;
  cloudMismatch: boolean;
  thumbCacheVersion: number;
  toast: string | null;
  setActiveView: (view: ActiveView) => void;
  toggleSidebarCollapsed: () => void;
  setTransferWidgetOpen: (open: boolean) => void;
  setTransferWidgetMinimized: (min: boolean) => void;
  setCloudMismatch: (v: boolean) => void;
  bumpThumbCacheVersion: () => void;
  setTheme: (theme: ThemeMode) => void;
  setAccentColor: (accent: AccentColor) => void;
  setCustomShortcuts: (shortcuts: Record<string, string>) => void;
  setTransfersPanelOpen: (open: boolean) => void;
  setOffline: (offline: boolean) => void;
  setSyncState: (state: string) => void;
  setSyncMeta: (meta: { state?: string; error?: string | null; lastSyncAt?: number | null; lastVfsMsgId?: number | null }) => void;
  setQrUri: (uri: string | null) => void;
  openPlayer: (node: NodeDTO, drive?: DriveType) => void;
  closePlayer: () => void;
  addConflict: (conflict: ConflictDTO) => void;
  removeConflict: (id: string) => void;
  openUploadModal: (files: File[], isFolder?: boolean) => void;
  openLocalDirUploadModal: (dir: PendingLocalDir) => void;
  openLocalDirsUploadModal: (dirs: PendingLocalDir[], looseFiles?: string[]) => void;
  closeUploadModal: () => void;
  setQrConfigOpen: (open: boolean) => void;
  setVaultWizardOpen: (open: boolean) => void;
  setNoticeOpen: (open: boolean) => void;
  setChannelModalOpen: (open: boolean) => void;
  setUpdateModalInfo: (info: UpdateCheckDTO | null) => void;
  showToast: (msg: string, opts?: ToastOptions) => void;
}

export const useUiStore = create<UiState>((set) => ({
  activeView: 'drive',
  theme: 'dark',
  accentColor: 'cyan',
  customShortcuts: {},
  transfersPanelOpen: false,
  offline: false,
  syncState: 'synced',
  syncError: null,
  lastSyncAt: null,
  lastVfsMsgId: null,
  qrUri: null,
  playerNode: null,
  playerDrive: null,
  conflicts: [],
  uploadModalOpen: false,
  pendingFiles: [],
  pendingUploadIsFolder: false,
  pendingLocalDir: null,
  pendingLocalDirs: [],
  pendingLooseFiles: [],
  qrConfigOpen: false,
  vaultWizardOpen: false,
  noticeOpen: false,
  channelModalOpen: false,
  updateModalInfo: null,
  sidebarCollapsed: typeof window !== 'undefined' && window.localStorage.getItem('aerodrive-sidebar-collapsed') === 'true',
  transferWidgetOpen: false,
  transferWidgetMinimized: false,
  cloudMismatch: false,
  thumbCacheVersion: 0,
  toast: null,

  setActiveView: (activeView) => set({ activeView }),
  toggleSidebarCollapsed: () =>
    set((s) => {
      const next = !s.sidebarCollapsed;
      try { window.localStorage.setItem('aerodrive-sidebar-collapsed', String(next)); } catch { /* ignore */ }
      return { sidebarCollapsed: next };
    }),
  setTransferWidgetOpen: (transferWidgetOpen) => set({ transferWidgetOpen }),
  setTransferWidgetMinimized: (transferWidgetMinimized) => set({ transferWidgetMinimized }),
  setCloudMismatch: (cloudMismatch) => set({ cloudMismatch }),
  bumpThumbCacheVersion: () => set((s) => ({ thumbCacheVersion: s.thumbCacheVersion + 1 })),
  setTheme: (theme) => {
    document.documentElement.setAttribute('data-theme', theme);
    const meta = document.querySelector('meta[name="theme-color"]');
    if (meta) {
      meta.setAttribute('content', theme === 'light' ? '#f8fafc' : theme === 'high-contrast' ? '#000000' : '#0b0f17');
    }
    try {
      const cap = (window as unknown as {
        Capacitor?: { Plugins?: { EngineBridge?: { setSystemBarsTheme?: (opts: { isDark: boolean }) => Promise<void> } } };
      }).Capacitor?.Plugins?.EngineBridge;
      if (cap?.setSystemBarsTheme) void cap.setSystemBarsTheme({ isDark: theme !== 'light' }).catch(() => undefined);
    } catch { /* ignore */ }
    set((s) => {
      applyAccentPalette(s.accentColor, theme);
      return { theme };
    });
  },
  setAccentColor: (accentColor) => {
    set((s) => {
      applyAccentPalette(accentColor, s.theme);
      return { accentColor };
    });
  },
  setCustomShortcuts: (customShortcuts) => set({ customShortcuts }),
  setTransfersPanelOpen: (transfersPanelOpen) => set({ transfersPanelOpen }),
  setOffline: (offline) => set({ offline }),
  setSyncState: (syncState) => set({ syncState }),
  setSyncMeta: (meta) =>
    set((s) => ({
      syncState: meta.state ?? s.syncState,
      syncError: meta.error !== undefined ? meta.error : s.syncError,
      lastSyncAt: meta.lastSyncAt !== undefined ? meta.lastSyncAt : s.lastSyncAt,
      lastVfsMsgId: meta.lastVfsMsgId !== undefined ? meta.lastVfsMsgId : s.lastVfsMsgId,
    })),
  setQrUri: (qrUri) => set({ qrUri }),
  openPlayer: (playerNode, playerDrive) => set({ playerNode, playerDrive: playerDrive ?? null }),
  closePlayer: () => set({ playerNode: null, playerDrive: null }),
  addConflict: (conflict) =>
    set((s) => ({ conflicts: [...s.conflicts.filter((c) => c.id !== conflict.id), conflict] })),
  removeConflict: (id) => set((s) => ({ conflicts: s.conflicts.filter((c) => c.id !== id) })),
  openUploadModal: (pendingFiles, isFolder = false) =>
    set({ pendingFiles, pendingUploadIsFolder: isFolder, pendingLocalDir: null, pendingLocalDirs: [], pendingLooseFiles: [], uploadModalOpen: true }),
  openLocalDirUploadModal: (pendingLocalDir) =>
    set({ pendingFiles: [], pendingUploadIsFolder: true, pendingLocalDir, pendingLocalDirs: [pendingLocalDir], pendingLooseFiles: [], uploadModalOpen: true }),
  openLocalDirsUploadModal: (pendingLocalDirs, pendingLooseFiles = []) =>
    set({ pendingFiles: [], pendingUploadIsFolder: true, pendingLocalDir: pendingLocalDirs[0] ?? null, pendingLocalDirs, pendingLooseFiles, uploadModalOpen: true }),
  closeUploadModal: () =>
    set({ pendingFiles: [], pendingUploadIsFolder: false, pendingLocalDir: null, pendingLocalDirs: [], pendingLooseFiles: [], uploadModalOpen: false }),
  setQrConfigOpen: (qrConfigOpen) => set({ qrConfigOpen }),
  setVaultWizardOpen: (vaultWizardOpen) => set({ vaultWizardOpen }),
  setNoticeOpen: (noticeOpen) => set({ noticeOpen }),
  setChannelModalOpen: (channelModalOpen) => set({ channelModalOpen }),
  setUpdateModalInfo: (updateModalInfo) => set({ updateModalInfo }),
  showToast: (msg, opts) => {
    const now = Date.now();
    if (msg === lastToastMeta.msg && now - lastToastMeta.at < 1200) return;
    lastToastMeta = { msg, at: now };
    const isErr = opts?.type === 'error' || /fail|error|invalid|cannot/i.test(msg);
    const duration = opts?.duration ?? (isErr ? 3800 : 2600);
    set({ toast: msg });
    const toastOpts = {
      duration,
      ...(opts?.onAction ? { action: { label: opts.actionLabel ?? 'Undo', onClick: opts.onAction } } : {}),
    };
    const id = isErr ? sonnerToast.error(msg, toastOpts) : sonnerToast(msg, toastOpts);
    const existing = activeToastTimers.get(id);
    if (existing !== undefined) window.clearTimeout(existing);
    const timer = window.setTimeout(() => {
      sonnerToast.dismiss(id);
      activeToastTimers.delete(id);
    }, duration + 500);
    activeToastTimers.set(id, timer);
  },
}));
