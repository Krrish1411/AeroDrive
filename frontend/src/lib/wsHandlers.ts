import { wipeVaultBiometric } from './vaultBiometric';
import { useDriveStore } from '../stores/useDriveStore';
import { useTransferStore } from '../stores/useTransferStore';
import { useVaultStore } from '../stores/useVaultStore';
import { useUiStore } from '../stores/useUiStore';
import type { ConflictDTO, DriveType } from './types';

export interface WSFrame {
  type: string;
  ts: number;
  payload: Record<string, unknown>;
}

let refreshDebounceTimer: number | null = null;
const lastSeenVfsMsgIdByDrive: Record<DriveType, number> = {
  normal: 0,
  vault: 0,
};

export function resetVfsMsgIds(): void {
  lastSeenVfsMsgIdByDrive.normal = 0;
  lastSeenVfsMsgIdByDrive.vault = 0;
}

export function getLastSeenVfsMsgId(drive: DriveType): number {
  return lastSeenVfsMsgIdByDrive[drive];
}

export function clearRefreshDebounce(): void {
  if (refreshDebounceTimer !== null) {
    window.clearTimeout(refreshDebounceTimer);
    refreshDebounceTimer = null;
  }
}

export function triggerLiveDriveRefresh(drive?: unknown): void {
  const targetDrive = drive === 'normal' || drive === 'vault' ? drive : undefined;
  if (targetDrive && targetDrive !== useDriveStore.getState().drive) {
    if (typeof window !== 'undefined') {
      window.dispatchEvent(new CustomEvent('aerodrive:drive-refresh', { detail: { drive: targetDrive } }));
    }
    return;
  }
  if (refreshDebounceTimer !== null) window.clearTimeout(refreshDebounceTimer);
  refreshDebounceTimer = window.setTimeout(() => {
    refreshDebounceTimer = null;
    void useDriveStore.getState().fetchNodes({ silent: true });
    void useDriveStore.getState().fetchStats();
    if (typeof window !== 'undefined') {
      window.dispatchEvent(new CustomEvent('aerodrive:drive-refresh', { detail: { drive: targetDrive } }));
    }
  }, 250);
}

export function dispatchWSFrame(frame: WSFrame): void {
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
      } else if (p.reason === 'logout' || p.reason === 'api_credentials_changed') {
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
      resetVfsMsgIds();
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
      const driveKey: DriveType = p.drive === 'vault' ? 'vault' : 'normal';
      const vfsMsgId = typeof p.vfs_msg_id === 'number' ? p.vfs_msg_id : 0;
      const isNewSnapshot = vfsMsgId > lastSeenVfsMsgIdByDrive[driveKey];
      if (isNewSnapshot) lastSeenVfsMsgIdByDrive[driveKey] = vfsMsgId;
      const didPull = p.pulled === true || isNewSnapshot || (typeof p.restored_nodes === 'number' && p.restored_nodes > 0);
      if (p.state === 'synced' && didPull) {
        triggerLiveDriveRefresh(driveKey);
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
    case 'mount.edit_blocked': {
      const msg = typeof p.message === 'string' && p.message.trim()
        ? p.message
        : 'File is too large for in-place editing on mounted drive. Copy locally to edit.';
      useUiStore.getState().showToast(msg, { type: 'error' });
      break;
    }
    case 'mount.edit_warning': {
      const msg = typeof p.message === 'string' && p.message.trim()
        ? p.message
        : 'Re-uploading edited file (uses full file bandwidth). You can disable this notice in Settings.';
      useUiStore.getState().showToast(msg);
      break;
    }
    case 'auth.qr_token': {
      if (typeof p.qr_uri === 'string') {
        useUiStore.getState().setQrUri(p.qr_uri);
      }
      break;
    }
    case 'auth.qr_error': {
      useUiStore.getState().setQrUri('');
      const msg = typeof p.message === 'string' && p.message.trim() ? p.message : 'QR login failed — please try again.';
      useUiStore.getState().showToast(msg);
      break;
    }
    case 'auth.authenticated': {
      useUiStore.getState().setQrUri('');
      window.dispatchEvent(new CustomEvent('aerodrive:auth-authenticated'));
      break;
    }
    default:
      break;
  }
}
