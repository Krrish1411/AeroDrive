import { afterEach, describe, expect, it, vi } from 'vitest';
import * as apiMod from '../api';
import { ApiError, formatBytes, formatDuration } from '../api';
import { downloadDriveFile } from '../download';
import { connectWebSocket, disconnectWebSocket } from '../ws';
import { useVaultStore } from '../../stores/useVaultStore';
import { useUiStore } from '../../stores/useUiStore';
import { useDriveStore } from '../../stores/useDriveStore';

describe('formatBytes & formatDuration', () => {
  it('formats byte values safely including zero and NaN', () => {
    expect(formatBytes(0)).toBe('0 B');
    expect(formatBytes(512)).toBe('512 B');
    expect(formatBytes(1024)).toBe('1.00 KB');
    expect(formatBytes(1048576)).toBe('1.00 MB');
    expect(formatBytes(Number.NaN)).toBe('0 B');
  });

  it('formats durations as MM:SS', () => {
    expect(formatDuration(0)).toBe('00:00');
    expect(formatDuration(65)).toBe('01:05');
    expect(formatDuration(3600)).toBe('60:00');
  });
});

describe('ApiError', () => {
  it('preserves status, code, message, and retryAfterSec', () => {
    const err = new ApiError(429, 'FLOOD_WAIT', 'Slow down', 42);
    expect(err).toBeInstanceOf(Error);
    expect(err.name).toBe('ApiError');
    expect(err.status).toBe(429);
    expect(err.code).toBe('FLOOD_WAIT');
    expect(err.message).toBe('Slow down');
    expect(err.retryAfterSec).toBe(42);
  });
});

describe('downloadDriveFile platform routing', () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('routes desktop downloads through /api/v1/transfers/download', async () => {
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockResolvedValueOnce(
      new Response(JSON.stringify({ saved_path: '/tmp/movie.mp4', name: 'movie.mp4' }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      })
    );

    const msg = await downloadDriveFile('normal', 'node-1', 'movie.mp4');
    expect(msg).toBe('Saved to Downloads: movie.mp4');
    expect(fetchMock).toHaveBeenCalledTimes(1);
    const calledUrl = String(fetchMock.mock.calls[0][0]);
    expect(calledUrl).toContain('/api/v1/transfers/download');
  });
});

describe('ws.ts connection guard & event handlers', () => {
  const origWS = globalThis.WebSocket;
  const origDoc = globalThis.document;
  const origWin = globalThis.window;

  class MockWebSocket {
    static CONNECTING = 0;
    static OPEN = 1;
    static CLOSING = 2;
    static CLOSED = 3;
    static instances: MockWebSocket[] = [];
    readyState = MockWebSocket.OPEN;
    onopen: (() => void) | null = null;
    onmessage: ((ev: { data: string }) => void) | null = null;
    onclose: (() => void) | null = null;
    onerror: (() => void) | null = null;
    constructor(public url: string) {
      MockWebSocket.instances.push(this);
    }
    close() {
      this.readyState = MockWebSocket.CLOSED;
      this.onclose?.();
    }
  }

  afterEach(() => {
    disconnectWebSocket();
    globalThis.WebSocket = origWS;
    Object.defineProperty(globalThis, 'document', { configurable: true, value: origDoc });
    Object.defineProperty(globalThis, 'window', { configurable: true, value: origWin });
    MockWebSocket.instances = [];
    vi.restoreAllMocks();
  });

  it('prevents duplicate active sockets and handles vault cache_reset, drive.refresh, storage.channel_missing & vfs.integrity_blocked', () => {
    const noop = () => undefined;
    Object.defineProperty(globalThis, 'window', {
      configurable: true,
      value: {
        addEventListener: noop,
        removeEventListener: noop,
        dispatchEvent: noop,
        setInterval: () => 1,
        setTimeout: (fn: () => void) => { fn(); return 1; },
        clearTimeout: noop,
        localStorage: { getItem: () => null, setItem: noop, removeItem: noop },
        CustomEvent: class { constructor(public type: string) {} },
      },
    });
    Object.defineProperty(globalThis, 'document', {
      configurable: true,
      value: { visibilityState: 'visible', addEventListener: noop, removeEventListener: noop },
    });
    globalThis.WebSocket = MockWebSocket as unknown as typeof WebSocket;

    vi.spyOn(apiMod, 'getLaunchToken').mockReturnValue('test-token-ws');
    useVaultStore.setState({ initialized: true, unlocked: true });
    useUiStore.setState({ channelModalOpen: false });
    const toastSpy = vi.spyOn(useUiStore.getState(), 'showToast').mockImplementation(() => undefined);
    const fetchNodesSpy = vi.spyOn(useDriveStore.getState(), 'fetchNodes').mockResolvedValue();
    const fetchStatsSpy = vi.spyOn(useDriveStore.getState(), 'fetchStats').mockResolvedValue();

    connectWebSocket();
    connectWebSocket(); // Must reuse existing OPEN socket.
    expect(MockWebSocket.instances).toHaveLength(1);

    const ws = MockWebSocket.instances[0];
    ws.onmessage?.({ data: JSON.stringify({ type: 'vault.locked', ts: 1, payload: { reason: 'cache_reset' } }) });
    expect(useVaultStore.getState().unlocked).toBe(false);
    expect(useVaultStore.getState().initialized).toBe(false);

    ws.onmessage?.({ data: JSON.stringify({ type: 'drive.refresh', ts: 2, payload: { drive: 'normal' } }) });
    expect(fetchNodesSpy).toHaveBeenCalled();

    ws.onmessage?.({ data: JSON.stringify({ type: 'storage.channel_missing', ts: 3, payload: {} }) });
    expect(useUiStore.getState().channelModalOpen).toBe(true);
    expect(fetchStatsSpy).toHaveBeenCalled();

    ws.onmessage?.({ data: JSON.stringify({ type: 'vfs.integrity_blocked', ts: 4, payload: { message: 'Drop blocked' } }) });
    expect(toastSpy).toHaveBeenCalled();

    const dispatched: string[] = [];
    (globalThis.window as unknown as { dispatchEvent: (e: { type: string }) => void }).dispatchEvent = (e) => {
      dispatched.push(e.type);
    };
    useVaultStore.setState({ unlocked: true });
    ws.onmessage?.({ data: JSON.stringify({ type: 'auth.session_reset', ts: 5, payload: { reason: 'config_import' } }) });
    expect(useVaultStore.getState().unlocked).toBe(false);
    expect(dispatched).toContain('aerodrive:session-expired');
  });
});
