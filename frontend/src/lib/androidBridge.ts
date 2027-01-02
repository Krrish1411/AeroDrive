import { Capacitor, registerPlugin } from '@capacitor/core';
import { configureApi } from './api';
import { connectWebSocket, disconnectWebSocket } from './ws';

interface EngineEndpoint {
  url: string;
  port: number;
  token: string;
}

interface EngineBridgePlugin {
  startEngine(): Promise<{ started: boolean }>;
  getEngineEndpoint(): Promise<EngineEndpoint>;
  setTransferActive(opts: { active: boolean }): Promise<{ active: boolean }>;
  openNotificationChannelSettings?(opts?: { channelId?: string }): Promise<void>;
  requestNotificationPermission?(): Promise<{ granted: boolean }>;
  addListener?(eventName: 'fgsTimeout', listener: (ev: { reason?: string }) => void): Promise<{ remove: () => Promise<void> }>;
  addListener?(eventName: 'fgsStateChanged', listener: (ev: { active?: boolean; reason?: string }) => void): Promise<{ remove: () => Promise<void> }>;
  addListener?(eventName: 'engineExited', listener: (ev: { exitCode?: number }) => void): Promise<{ remove: () => Promise<void> }>;
}

const EngineBridge = registerPlugin<EngineBridgePlugin>('EngineBridge');
let reconnectInFlight: Promise<boolean> | null = null;
let notifRequested = false;
let lastEndpointUrl = '';
let lastEndpointToken = '';

export async function openAndroidNotificationSettings(channelId?: string): Promise<void> {
  if (!Capacitor.isNativePlatform()) return;
  await EngineBridge.openNotificationChannelSettings?.({ channelId });
}

export async function requestAndroidNotificationPermission(): Promise<boolean> {
  if (!Capacitor.isNativePlatform() || !EngineBridge.requestNotificationPermission) return false;
  const res = await EngineBridge.requestNotificationPermission();
  return Boolean(res?.granted);
}

function delay(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

/**
 * Connects the frontend API client to the embedded Go libaerodrive.so engine
 * when running inside the Capacitor 8 Android shell. No-op on desktop/web.
 */
export async function connectAndroidEngine(): Promise<boolean> {
  if (!Capacitor.isNativePlatform()) {
    return false;
  }
  try {
    await EngineBridge.startEngine();
  } catch {
    // Engine service may already be starting.
  }
  const maxAttempts = 25;
  for (let i = 0; i < maxAttempts; i++) {
    try {
      const endpoint = await EngineBridge.getEngineEndpoint();
      if (endpoint?.url && endpoint?.token) {
        lastEndpointUrl = endpoint.url;
        lastEndpointToken = endpoint.token;
        configureApi(endpoint.url, endpoint.token);
        if (!notifRequested) {
          notifRequested = true;
          void requestAndroidNotificationPermission().catch(() => undefined);
        }
        return true;
      }
    } catch {
      // Wait for libaerodrive.so stdout ready handshake.
    }
    await delay(200);
  }
  return false;
}

/**
 * Singleton-locked reconnect for Android resume / unreachable engine recovery.
 */
export function reconnectAndroidEngine(): Promise<boolean> {
  if (!Capacitor.isNativePlatform()) {
    return Promise.resolve(false);
  }
  if (reconnectInFlight) {
    return reconnectInFlight;
  }
  const prevUrl = lastEndpointUrl;
  const prevToken = lastEndpointToken;
  reconnectInFlight = connectAndroidEngine()
    .then((ok) => {
      if (ok) {
        if (lastEndpointUrl !== prevUrl || lastEndpointToken !== prevToken) {
          disconnectWebSocket();
        }
        connectWebSocket();
      }
      return ok;
    })
    .finally(() => {
      reconnectInFlight = null;
    });
  return reconnectInFlight;
}

function subscribeBridgeEvent<T>(
  eventName: 'fgsTimeout' | 'fgsStateChanged' | 'engineExited',
  handler: (ev: T) => void
): () => void {
  if (!Capacitor.isNativePlatform() || !EngineBridge.addListener) {
    return () => undefined;
  }
  let disposed = false;
  let removeFn: (() => Promise<void>) | null = null;
  void (EngineBridge.addListener as (name: string, fn: (ev: T) => void) => Promise<{ remove: () => Promise<void> }>)(eventName, (ev) => {
    if (!disposed) handler(ev);
  })
    .then((handle) => {
      if (disposed) {
        void handle.remove().catch(() => undefined);
      } else {
        removeFn = handle.remove;
      }
    })
    .catch(() => undefined);
  return () => {
    disposed = true;
    if (removeFn) {
      void removeFn().catch(() => undefined);
      removeFn = null;
    }
  };
}

/**
 * Subscribes to Android 15/16 dataSync foreground-service timeout broadcasts.
 */
export function subscribeAndroidFgsTimeout(onTimeout: (reason: string) => void): () => void {
  return subscribeBridgeEvent<{ reason?: string }>('fgsTimeout', (ev) => {
    onTimeout(ev?.reason || 'fgs_timeout');
  });
}

/**
 * Subscribes to Android foreground-service active/demoted/rejected state changes.
 */
export function subscribeAndroidFgsStateChanged(
  onChange: (active: boolean, reason?: string) => void
): () => void {
  return subscribeBridgeEvent<{ active?: boolean; reason?: string }>('fgsStateChanged', (ev) => {
    onChange(Boolean(ev?.active), ev?.reason);
  });
}

/**
 * Subscribes to unexpected embedded Go engine exit broadcasts.
 */
export function subscribeAndroidEngineExited(onExit: (exitCode: number) => void): () => void {
  return subscribeBridgeEvent<{ exitCode?: number }>('engineExited', (ev) => {
    onExit(typeof ev?.exitCode === 'number' ? ev.exitCode : -1);
  });
}
