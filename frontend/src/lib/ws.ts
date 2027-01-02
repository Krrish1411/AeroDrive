import { apiRequest, getApiBaseUrl, getLaunchToken } from './api';
import { wipeVaultBiometric } from './vaultBiometric';
import { useDriveStore } from '../stores/useDriveStore';
import { useTransferStore } from '../stores/useTransferStore';
import { useVaultStore } from '../stores/useVaultStore';
import { useUiStore } from '../stores/useUiStore';
import type { ConflictDTO } from './types';

interface WSFrame {
  type: string;
  ts: number;
  payload: Record<string, unknown>;
}

let socket: WebSocket | null = null;
let reconnectTimer: number | null = null;
let closedManually = false;
let netListenersBound = false;
let hasConnectedOnce = false;
let refreshDebounceTimer: number | null = null;
let lastSeenVfsMsgId = 0;

function triggerLiveDriveRefresh(drive?: unknown): void {
  if (refreshDebounceTimer !== null) window.clearTimeout(refreshDebounceTimer);
  refreshDebounceTimer = window.setTimeout(() => {
    refreshDebounceTimer = null;
    void useDriveStore.getState().fetchNodes({ silent: true });
    void useDriveStore.getState().fetchStats();
    window.dispatchEvent(
      new CustomEvent('aerodrive:drive-refresh', {
        detail: { drive: typeof drive === 'string' ? drive : undefined },
      })
    );
  }, 250);
}

function handleBrowserOnline(): void {
  void apiRequest<{ online: boolean; offline_mode: boolean }>('/api/v1/system/net-check', { method: 'POST' })
    .then((res) => {
      const off = res.offline_mode === true || res.online === false;
      useUiStore.getState().setOffline(off);
      if (!off) {
        void useDriveStore.getState().fetchNodes();
        void useDriveStore.getState().fetchStats();
      }
    })
    .catch(() => { /* wait for net_monitor WS update */ });
}

function handleBrowserOffline(): void {
  useUiStore.getState().setOffline(true);
  void apiRequest('/api/v1/system/net-check', { method: 'POST' }).catch(() => {});
}

function handleVisibilityChange(): void {
  if (document.visibilityState === 'visible') triggerLiveDriveRefresh();
}

function ensureNetworkListeners(): void {
  if (netListenersBound || typeof window === 'undefined') return;
  netListenersBound = true;
  if (typeof navigator !== 'undefined' && navigator.onLine === false) {
    useUiStore.getState().setOffline(true);
  }
  window.addEventListener('online', handleBrowserOnline);
  window.addEventListener('offline', handleBrowserOffline);
  document.addEventListener('visibilitychange', handleVisibilityChange);
}

export function connectWebSocket(): void {
  const token = getLaunchToken();
  if (!token) return;
  if (socket && (socket.readyState === WebSocket.OPEN || socket.readyState === WebSocket.CONNECTING)) {
    return;
  }

  closedManually = false;
  ensureNetworkListeners();
  const wsBase = getApiBaseUrl().replace(/^http/i, 'ws');
  const url = `${wsBase}/ws?token=${encodeURIComponent(token)}`;

  try {
    socket = new WebSocket(url);
  } catch {
    scheduleReconnect();
    return;
  }

  socket.onopen = () => {
    if (typeof navigator !== 'undefined' && navigator.onLine === false) {
      useUiStore.getState().setOffline(true);
    }
    if (hasConnectedOnce) {
      triggerLiveDriveRefresh();
    }
    hasConnectedOnce = true;
  };

  socket.onmessage = (ev) => {
    try {
      const frame = JSON.parse(String(ev.data)) as WSFrame;
      dispatchFrame(frame);
    } catch {
      // Ignore malformed telemetry frames.
    }
  };

  socket.onclose = () => {
    socket = null;
    if (!closedManually) {
      scheduleReconnect();
    }
  };
}

export function disconnectWebSocket(): void {
  closedManually = true;
  lastSeenVfsMsgId = 0;
  if (reconnectTimer !== null) {
    window.clearTimeout(reconnectTimer);
    reconnectTimer = null;
  }
  if (refreshDebounceTimer !== null) {
    window.clearTimeout(refreshDebounceTimer);
    refreshDebounceTimer = null;
  }
  if (netListenersBound && typeof window !== 'undefined') {
    window.removeEventListener?.('online', handleBrowserOnline);
    window.removeEventListener?.('offline', handleBrowserOffline);
    if (typeof document !== 'undefined') {
      document.removeEventListener?.('visibilitychange', handleVisibilityChange);
    }
    netListenersBound = false;
  }
  socket?.close();
  socket = null;
}

function scheduleReconnect(): void {
  if (reconnectTimer !== null) return;
  reconnectTimer = window.setTimeout(() => {
    reconnectTimer = null;
    connectWebSocket();
  }, 3000);
}

function dispatchFrame(frame: WSFrame): void {
  const p = frame.payload ?? {};
  switch (frame.type) {
    case 'system.ram':
    case 'ram.stats': {
      const t = useTransferStore.getState();
      if (typeof p.ram_used_bytes === 'number') {
        t.setRamUsedMB(Math.max(1, Math.round(p.ram_used_bytes / (1024 * 1024))));
      }
      if (typeof p.ram_cap_mb === 'number') {
        t.setRamCapMB(p.ram_cap_mb);
      }
      break;
    }
    case 'network.status': {
      const offline = p.offline_mode === true || p.online === false;
      const wasOffline = useUiStore.getState().offline;
      useUiStore.getState().setOffline(offline);
      if (wasOffline && !offline) {
        void useDriveStore.getState().fetchNodes();
        void useDriveStore.getState().fetchStats();
      }
      break;
    }
    case 'transfer.progress': {
      const jobId = typeof p.job_id === 'string' ? p.job_id : '';
      const wasCompleted =
        jobId !== '' &&
        useTransferStore.getState().jobs.some((j) => j.id === jobId && j.status === 'completed');
      useTransferStore.getState().upsertProgress(p);
      if (p.direction === 'download' && p.status === 'completed' && !wasCompleted && p.target === 'disk') {
        useUiStore.getState().showToast(`Saved to Downloads/AeroDrive: ${String(p.name ?? 'file')}`);
      }
      if (p.status === 'running') {
        useUiStore.getState().setTransferWidgetOpen(true);
      }
      break;
    }
    case 'transfer.dir_summary': {
      const uploaded = typeof p.uploaded_count === 'number' ? p.uploaded_count : (typeof p.uploaded === 'number' ? p.uploaded : 0);
      const deduped = typeof p.deduped_count === 'number' ? p.deduped_count : 0;
      const failed = typeof p.failed_count === 'number' ? p.failed_count : (typeof p.failed === 'number' ? p.failed : 0);
      const parts = [`${uploaded} uploaded`];
      if (deduped > 0) parts.push(`${deduped} instant dedup`);
      if (failed > 0) parts.push(`${failed} failed`);
      const msg = failed > 0 ? `Folder upload finished: ${parts.join(', ')}.` : `Folder upload complete (${parts.join(', ')}).`;
      useUiStore.getState().showToast(msg);
      triggerLiveDriveRefresh(p.drive);
      break;
    }
    case 'pcsync.file_ready': {
      triggerLiveDriveRefresh(p.drive);
      break;
    }
    case 'drive.refresh': {
      if (p.reason === 'fuse_thumb') {
        useUiStore.getState().bumpThumbCacheVersion();
      }
      triggerLiveDriveRefresh(p.drive);
      break;
    }
    case 'flood.wait': {
      if (typeof p.seconds === 'number') {
        useTransferStore.getState().setFloodWaitSec(p.seconds);
      }
      break;
    }
    case 'vault.locked': {
      useVaultStore.getState().markLocked();
      if (p.reason === 'cache_reset') {
        useVaultStore.getState().markInitialized(false);
        void wipeVaultBiometric();
      }
      break;
    }
    case 'auth.session_reset':
    case 'auth.session_expired': {
      void wipeVaultBiometric();
      useVaultStore.getState().markLocked();
      useDriveStore.getState().clearSelection();
      useTransferStore.getState().clearAll();
      useUiStore.getState().setTransferWidgetOpen(false);
      useUiStore.getState().showToast(
        frame.type === 'auth.session_reset'
          ? 'API credentials changed — please sign in again.'
          : 'Telegram session expired — please sign in again.'
      );
      window.dispatchEvent(new CustomEvent('aerodrive:session-expired'));
      break;
    }
    case 'storage.channel_missing': {
      lastSeenVfsMsgId = 0;
      useDriveStore.getState().clearSelection();
      useTransferStore.getState().clearAll();
      useUiStore.getState().setTransferWidgetOpen(false);
      useUiStore.getState().bumpThumbCacheVersion();
      void useDriveStore.getState().fetchNodes();
      void useDriveStore.getState().fetchStats();
      useUiStore.getState().setCloudMismatch(false);
      useUiStore.getState().setSyncMeta({ state: 'error', error: 'Storage channel not found' });
      useUiStore.getState().showToast('Telegram storage channel not found. Local cache cleared — please link or create a channel.');
      useUiStore.getState().setChannelModalOpen(true);
      break;
    }
    case 'sync.status': {
      const ui = useUiStore.getState();
      ui.setSyncMeta({
        state: typeof p.state === 'string' ? p.state : undefined,
        error: typeof p.error === 'string' ? p.error : (p.state === 'synced' ? null : undefined),
        lastSyncAt: typeof p.last_sync_at === 'number' ? p.last_sync_at : undefined,
        lastVfsMsgId: typeof p.vfs_msg_id === 'number' ? p.vfs_msg_id : undefined,
      });
      const vfsMsgId = typeof p.vfs_msg_id === 'number' ? p.vfs_msg_id : 0;
      const isNewSnapshot = vfsMsgId > lastSeenVfsMsgId;
      if (vfsMsgId > lastSeenVfsMsgId) lastSeenVfsMsgId = vfsMsgId;
      const didPull = p.pulled === true || isNewSnapshot || (typeof p.restored_nodes === 'number' && p.restored_nodes > 0);
      if (p.state === 'synced' && didPull) {
        triggerLiveDriveRefresh(p.drive);
      }
      break;
    }
    case 'sync.conflict': {
      useUiStore.getState().addConflict(p as unknown as ConflictDTO);
      break;
    }
    case 'sync.conflict_overflow': {
      const cap = typeof p.cap === 'number' ? p.cap : 200;
      useUiStore.getState().showToast(`Sync conflicts hit the ${cap}-item limit. Please resolve existing conflicts to see new ones.`);
      break;
    }
    case 'vfs.integrity_blocked': {
      useUiStore.getState().showToast('Cloud VFS sync paused by Safety Guard — unexpected file drop detected.');
      break;
    }
    case 'auth.qr_token': {
      if (typeof p.qr_uri === 'string') {
        useUiStore.getState().setQrUri(p.qr_uri);
      }
      break;
    }
    default:
      break;
  }
}
