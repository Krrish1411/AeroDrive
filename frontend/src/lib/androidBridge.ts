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
}

const EngineBridge = registerPlugin<EngineBridgePlugin>('EngineBridge');
let reconnectInFlight: Promise<boolean> | null = null;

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
        configureApi(endpoint.url, endpoint.token);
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
  reconnectInFlight = connectAndroidEngine()
    .then((ok) => {
      if (ok) {
        disconnectWebSocket();
        connectWebSocket();
      }
      return ok;
    })
    .finally(() => {
      reconnectInFlight = null;
    });
  return reconnectInFlight;
}
