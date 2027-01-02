import { useEffect, useState } from 'react';
import { getLaunchToken } from '../lib/api';

const MAX_CACHE = 120;
const MAX_CONCURRENT = 6;
const blobCache = new Map<string, string>();
const blobRefCounts = new Map<string, number>();
interface InFlightEntry {
  promise: Promise<string>;
  ctrl: AbortController;
  subscribers: number;
}
const inFlightByKey = new Map<string, InFlightEntry>();
let inFlightFetches = 0;
const waitQueue: Array<{ resolve: () => void; reject: (err: Error) => void; signal: AbortSignal; onAbort: () => void }> = [];

function acquireFetchSlot(signal: AbortSignal): Promise<void> {
  if (signal.aborted) return Promise.reject(new Error('aborted'));
  if (inFlightFetches < MAX_CONCURRENT) {
    inFlightFetches++;
    return Promise.resolve();
  }
  return new Promise<void>((resolve, reject) => {
    const entry = {
      resolve: () => { signal.removeEventListener('abort', onAbort); resolve(); },
      reject: (err: Error) => { signal.removeEventListener('abort', onAbort); reject(err); },
      signal,
      onAbort: () => {},
    };
    const onAbort = () => {
      const idx = waitQueue.indexOf(entry);
      if (idx >= 0) waitQueue.splice(idx, 1);
      reject(new Error('aborted'));
    };
    entry.onAbort = onAbort;
    signal.addEventListener('abort', onAbort, { once: true });
    waitQueue.push(entry);
  });
}

function releaseFetchSlot() {
  inFlightFetches = Math.max(0, inFlightFetches - 1);
  while (inFlightFetches < MAX_CONCURRENT && waitQueue.length > 0) {
    const next = waitQueue.shift()!;
    if (next.signal.aborted) continue;
    inFlightFetches++;
    next.resolve();
  }
}

function retainKey(key: string) {
  blobRefCounts.set(key, (blobRefCounts.get(key) ?? 0) + 1);
}

function releaseKey(key: string) {
  const next = (blobRefCounts.get(key) ?? 1) - 1;
  if (next <= 0) blobRefCounts.delete(key);
  else blobRefCounts.set(key, next);
}

function putCache(key: string, objUrl: string): string {
  const prev = blobCache.get(key);
  if (prev && prev !== objUrl) {
    if ((blobRefCounts.get(key) ?? 0) > 1) {
      URL.revokeObjectURL(objUrl);
      blobCache.delete(key);
      blobCache.set(key, prev);
      return prev;
    }
    URL.revokeObjectURL(prev);
  }
  if (blobCache.has(key)) blobCache.delete(key);
  blobCache.set(key, objUrl);
  if (blobCache.size > MAX_CACHE) {
    for (const [candidate, val] of blobCache) {
      if ((blobRefCounts.get(candidate) ?? 0) === 0 && candidate !== key) {
        URL.revokeObjectURL(val);
        blobCache.delete(candidate);
        if (blobCache.size <= MAX_CACHE) break;
      }
    }
  }
  return objUrl;
}

if (typeof document !== 'undefined') {
  document.addEventListener('visibilitychange', () => {
    if (document.visibilityState !== 'hidden') return;
    for (const [candidate, val] of blobCache) {
      if ((blobRefCounts.get(candidate) ?? 0) === 0) {
        URL.revokeObjectURL(val);
        blobCache.delete(candidate);
      }
    }
  });
}

let vaultCacheEpoch = 0;

export function clearVaultAuthedMediaCache(): void {
  vaultCacheEpoch++;
  for (const [key, entry] of inFlightByKey) {
    if (key.includes('/vault/')) {
      entry.ctrl.abort();
      inFlightByKey.delete(key);
    }
  }
  for (const [key, val] of blobCache) {
    if (key.includes('/vault/')) {
      URL.revokeObjectURL(val);
      blobCache.delete(key);
      blobRefCounts.delete(key);
    }
  }
}

export function clearAuthedMediaCache(): void {
  for (const val of blobCache.values()) {
    URL.revokeObjectURL(val);
  }
  blobCache.clear();
  blobRefCounts.clear();
}

export interface AuthedMediaUrlOptions {
  ephemeral?: boolean;
}

export function useAuthedMediaUrl(
  rawUrl: string | null,
  retryKey: string | number = 0,
  opts?: AuthedMediaUrlOptions
): { src: string | null; failed: boolean } {
  const ephemeral = Boolean(opts?.ephemeral);
  const [state, setState] = useState<{ src: string | null; failed: boolean }>({ src: null, failed: false });

  useEffect(() => {
    if (!rawUrl) {
      setState({ src: null, failed: false });
      return;
    }
    const cacheKey = `${rawUrl}#${retryKey}`;
    if (!ephemeral) {
      retainKey(cacheKey);
      const cached = blobCache.get(cacheKey);
      if (cached) {
        putCache(cacheKey, cached);
        setState({ src: cached, failed: false });
        return () => releaseKey(cacheKey);
      }
    }

    let unmounted = false;
    let createdObjUrl: string | null = null;
    let sharedEntry: InFlightEntry | null = null;
    let ephemCtrl: AbortController | null = null;
    setState({ src: null, failed: false });

    const revokeNow = () => {
      if (createdObjUrl) {
        URL.revokeObjectURL(createdObjUrl);
        createdObjUrl = null;
      }
    };
    const onVis = () => {
      if (ephemeral && document.visibilityState === 'hidden') {
        ephemCtrl?.abort();
        revokeNow();
      }
    };
    if (ephemeral) document.addEventListener('visibilitychange', onVis);

    const startVaultEpoch = cacheKey.includes('/vault/') ? vaultCacheEpoch : -1;
    const startFetch = (signal: AbortSignal): Promise<string> =>
      acquireFetchSlot(signal).then(() =>
        fetch(rawUrl, {
          headers: { Authorization: `Bearer ${getLaunchToken()}` },
          signal,
        })
          .then(async (res) => {
            if (!res.ok) throw new Error(`HTTP ${res.status}`);
            const blob = await res.blob();
            if (signal.aborted || (ephemeral && document.visibilityState === 'hidden')) {
              throw new Error('aborted');
            }
            const objUrl = URL.createObjectURL(blob);
            if (startVaultEpoch !== -1 && startVaultEpoch !== vaultCacheEpoch) {
              URL.revokeObjectURL(objUrl);
              throw new Error('vault_locked');
            }
            if (ephemeral) {
              createdObjUrl = objUrl;
              return objUrl;
            }
            return putCache(cacheKey, objUrl);
          })
          .finally(() => {
            releaseFetchSlot();
            if (!ephemeral) inFlightByKey.delete(cacheKey);
          })
      );

    let fetchPromise: Promise<string>;
    if (ephemeral) {
      ephemCtrl = new AbortController();
      fetchPromise = startFetch(ephemCtrl.signal);
    } else {
      const existing = inFlightByKey.get(cacheKey);
      if (existing && !existing.ctrl.signal.aborted) {
        existing.subscribers++;
        sharedEntry = existing;
      } else {
        const ctrl = new AbortController();
        sharedEntry = { promise: startFetch(ctrl.signal), ctrl, subscribers: 1 };
        inFlightByKey.set(cacheKey, sharedEntry);
      }
      fetchPromise = sharedEntry.promise;
    }

    void fetchPromise
      .then((objUrl) => {
        if (unmounted || (ephemeral && document.visibilityState === 'hidden')) return;
        setState({ src: objUrl, failed: false });
      })
      .catch(() => {
        if (!unmounted) setState({ src: null, failed: true });
      });

    return () => {
      unmounted = true;
      if (ephemeral) {
        ephemCtrl?.abort();
        document.removeEventListener('visibilitychange', onVis);
        revokeNow();
      } else {
        if (sharedEntry) {
          sharedEntry.subscribers--;
          if (sharedEntry.subscribers <= 0) {
            sharedEntry.ctrl.abort();
            if (inFlightByKey.get(cacheKey) === sharedEntry) inFlightByKey.delete(cacheKey);
          }
        }
        releaseKey(cacheKey);
      }
    };
  }, [rawUrl, retryKey, ephemeral]);

  if (!rawUrl) return { src: null, failed: false };
  return state;
}
