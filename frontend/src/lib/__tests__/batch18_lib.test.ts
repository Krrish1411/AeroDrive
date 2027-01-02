import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  ApiError,
  apiRequest,
  buildAuthedStreamPath,
  buildAuthedThumbPath,
  buildStreamUrl,
  buildThumbUrl,
  getApiBaseUrl,
  initApiFromRuntime,
} from '../api';
import { closeTopOverlay, registerOverlayCloseHandler } from '../androidBackNav';
import { isRetryableUploadError, retryTransientUploadRequest } from '../uploadRetry';
import { dispatchWSFrame, getLastSeenVfsMsgId, resetVfsMsgIds } from '../wsHandlers';
import * as vaultBio from '../vaultBiometric';
import { useDriveStore } from '../../stores/useDriveStore';
import { useVaultStore } from '../../stores/useVaultStore';

describe('Batch 18 lib regression tests', () => {
  afterEach(() => {
    vi.restoreAllMocks();
    resetVfsMsgIds();
  });

  it('M-H08: wipes vault biometrics on vault.locked logout & api_credentials_changed', () => {
    const wipeSpy = vi.spyOn(vaultBio, 'wipeVaultBiometric').mockResolvedValue(true);
    useVaultStore.setState({ unlocked: true });

    dispatchWSFrame({ type: 'vault.locked', ts: 1, payload: { reason: 'logout' } });
    expect(useVaultStore.getState().unlocked).toBe(false);
    expect(wipeSpy).toHaveBeenCalledTimes(1);

    useVaultStore.setState({ unlocked: true });
    dispatchWSFrame({ type: 'vault.locked', ts: 2, payload: { reason: 'api_credentials_changed' } });
    expect(wipeSpy).toHaveBeenCalledTimes(2);
  });

  it('M2-H21: apiRequest maps default timeout abort to REQUEST_TIMEOUT', async () => {
    vi.useFakeTimers();
    const origFetch = globalThis.fetch;
    globalThis.fetch = vi.fn((_url, init) => {
      return new Promise<Response>((_resolve, reject) => {
        const sig = init?.signal;
        sig?.addEventListener('abort', () => reject(new DOMException('Aborted', 'AbortError')));
      });
    }) as unknown as typeof fetch;

    try {
      const p = apiRequest('/api/v1/health');
      const assertion = expect(p).rejects.toMatchObject({ code: 'REQUEST_TIMEOUT' });
      await vi.advanceTimersByTimeAsync(20_100);
      await assertion;
    } finally {
      globalThis.fetch = origFetch;
      vi.useRealTimers();
    }
  });

  it('M2-H42: retryTransientUploadRequest retries 503/429 and skips 400', async () => {
    expect(isRetryableUploadError(new ApiError(503, 'ERR', 'down'))).toBe(true);
    expect(isRetryableUploadError(new ApiError(429, 'ERR', 'rate'))).toBe(true);
    expect(isRetryableUploadError(new ApiError(400, 'ERR', 'bad'))).toBe(false);

    vi.useFakeTimers();
    try {
      let calls = 0;
      const p = retryTransientUploadRequest(async () => {
        calls++;
        if (calls < 2) throw new ApiError(503, 'ERR', 'transient');
        return 'ok';
      });
      await vi.advanceTimersByTimeAsync(2500);
      expect(await p).toBe('ok');
      expect(calls).toBe(2);

      let badCalls = 0;
      await expect(
        retryTransientUploadRequest(async () => {
          badCalls++;
          throw new ApiError(400, 'ERR', 'bad');
        })
      ).rejects.toBeInstanceOf(ApiError);
      expect(badCalls).toBe(1);
    } finally {
      vi.useRealTimers();
    }
  });

  it('M3-H21: closeTopOverlay invokes only the most recently registered LIFO handler', () => {
    const events: string[] = [];
    const u1 = registerOverlayCloseHandler(() => {
      events.push('bottom');
    });
    const u2 = registerOverlayCloseHandler(() => {
      events.push('top');
    });

    expect(closeTopOverlay()).toBe(true);
    expect(events).toEqual(['top']);
    u2();
    u1();
  });

  it('M3-H27: ignores untrusted ?api= query and fails closed without ?ticket=', () => {
    const origWin = globalThis.window;
    const removeItem = vi.fn();
    Object.defineProperty(globalThis, 'window', {
      configurable: true,
      value: {
        location: {
          search: '?api=http://127.0.0.1:9999&token=secret123',
          origin: 'http://127.0.0.1:18420',
          pathname: '/',
        },
        history: { replaceState: vi.fn() },
        __AERODRIVE_CONFIG__: undefined,
      },
    });
    const origSession = globalThis.sessionStorage;
    Object.defineProperty(globalThis, 'sessionStorage', {
      configurable: true,
      value: { removeItem, getItem: () => null, setItem: vi.fn() },
    });

    try {
      initApiFromRuntime();
      expect(getApiBaseUrl()).toBe('http://127.0.0.1:18420');
      expect(removeItem).toHaveBeenCalledWith('aerodrive_token');
      expect(buildStreamUrl('normal', 'n1')).toBe('');
      expect(buildThumbUrl('normal', 'n1')).toBe('');
      expect(buildStreamUrl('normal', 'n1', 'tk1')).toContain('?ticket=tk1');
      expect(buildThumbUrl('normal', 'n1', 'tk1')).toContain('?ticket=tk1');
    } finally {
      Object.defineProperty(globalThis, 'window', { configurable: true, value: origWin });
      Object.defineProperty(globalThis, 'sessionStorage', { configurable: true, value: origSession });
    }
  });

  it('M3-H33: tracks lastSeenVfsMsgId per drive and skips inactive drive refresh', () => {
    vi.useFakeTimers();
    const origWin = globalThis.window;
    Object.defineProperty(globalThis, 'window', {
      configurable: true,
      value: {
        setTimeout: globalThis.setTimeout.bind(globalThis),
        clearTimeout: globalThis.clearTimeout.bind(globalThis),
        dispatchEvent: vi.fn(),
        CustomEvent: class { constructor(public type: string, public detail?: unknown) {} },
      },
    });
    try {
      useDriveStore.setState({ drive: 'vault' });
      const fetchNodesSpy = vi.spyOn(useDriveStore.getState(), 'fetchNodes').mockResolvedValue();
      const fetchStatsSpy = vi.spyOn(useDriveStore.getState(), 'fetchStats').mockResolvedValue();

      dispatchWSFrame({ type: 'sync.status', ts: 1, payload: { state: 'synced', drive: 'normal', vfs_msg_id: 500 } });
      vi.advanceTimersByTime(300);
      expect(getLastSeenVfsMsgId('normal')).toBe(500);
      expect(getLastSeenVfsMsgId('vault')).toBe(0);
      expect(fetchNodesSpy).not.toHaveBeenCalled();

      dispatchWSFrame({ type: 'sync.status', ts: 2, payload: { state: 'synced', drive: 'vault', vfs_msg_id: 120 } });
      vi.advanceTimersByTime(300);
      expect(getLastSeenVfsMsgId('vault')).toBe(120);
      expect(fetchNodesSpy).toHaveBeenCalledTimes(1);
      expect(fetchStatsSpy).toHaveBeenCalledTimes(1);
    } finally {
      Object.defineProperty(globalThis, 'window', { configurable: true, value: origWin });
      vi.useRealTimers();
    }
  });

  it('B32-32.4: buildAuthedStreamPath/buildAuthedThumbPath return valid header-authed URLs and callers never omit tickets', () => {
    const streamUrl = buildAuthedStreamPath('normal', 'n 1');
    const thumbPlain = buildAuthedThumbPath('vault', 'v1');
    const thumbQuery = buildAuthedThumbPath('normal', 'n1', 'v=2&u=10');

    expect(streamUrl).toContain('/api/v1/stream/normal/n%201');
    expect(streamUrl).not.toContain('?token=');
    expect(thumbPlain).toContain('/api/v1/thumbs/vault/v1');
    expect(thumbPlain).not.toContain('?');
    expect(thumbPlain).not.toContain('&');
    expect(thumbQuery).toContain('/api/v1/thumbs/normal/n1?v=2&u=10');
    expect(thumbQuery.startsWith('&')).toBe(false);
    expect(thumbQuery).not.toContain('?token=');

    const callers = [
      '../../features/drive/FileCard.tsx',
      '../../features/trash/TrashItemCard.tsx',
      '../../features/player/ImageLightbox.tsx',
      '../../hooks/usePdfThumbFallback.ts',
    ];
    for (const rel of callers) {
      const code = readFileSync(resolve(__dirname, rel), 'utf8');
      expect(code).not.toContain('buildThumbUrl(');
      expect(code).not.toContain('buildStreamUrl(');
    }
  });
});
