import { apiRequest, getApiBaseUrl, getLaunchToken } from './api';
import { useDriveStore } from '../stores/useDriveStore';
import { useUiStore } from '../stores/useUiStore';
import { clearRefreshDebounce, dispatchWSFrame, resetVfsMsgIds, triggerLiveDriveRefresh, type WSFrame } from './wsHandlers';

let socket: WebSocket | null = null;
let reconnectTimer: number | null = null;
let reconnectAttempt = 0;
let closedManually = false;
let netListenersBound = false;
let hasConnectedOnce = false;

function handleBrowserOnline(): void {
  if (reconnectTimer !== null) {
    window.clearTimeout(reconnectTimer);
    reconnectTimer = null;
  }
  reconnectAttempt = 0;
  connectWebSocket();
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
    useUiStore.getState().setWsConnected(false);
    scheduleReconnect();
    return;
  }

  socket.onopen = () => {
    reconnectAttempt = 0;
    useUiStore.getState().setWsConnected(true);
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
      dispatchWSFrame(frame);
    } catch {
      // Ignore malformed telemetry frames.
    }
  };

  socket.onclose = () => {
    socket = null;
    useUiStore.getState().setWsConnected(false);
    if (!closedManually) {
      scheduleReconnect();
    }
  };
}

export function disconnectWebSocket(): void {
  closedManually = true;
  reconnectAttempt = 0;
  resetVfsMsgIds();
  useUiStore.getState().setWsConnected(false);
  if (reconnectTimer !== null) {
    window.clearTimeout(reconnectTimer);
    reconnectTimer = null;
  }
  clearRefreshDebounce();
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

const BACKOFF_STEPS_MS = [2000, 4000, 8000, 15000, 30000];

function scheduleReconnect(): void {
  if (reconnectTimer !== null) return;
  const baseMs = BACKOFF_STEPS_MS[Math.min(reconnectAttempt, BACKOFF_STEPS_MS.length - 1)];
  reconnectAttempt++;
  const jitter = 0.8 + Math.random() * 0.4;
  const delayMs = Math.round(baseMs * jitter);
  reconnectTimer = window.setTimeout(() => {
    reconnectTimer = null;
    connectWebSocket();
  }, delayMs);
}
