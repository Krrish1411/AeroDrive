import { useEffect, useState } from 'react';
import { Capacitor } from '@capacitor/core';
import { getLaunchToken } from '../lib/api';

const MAX_CACHE = 120;
const blobCache = new Map<string, string>();
const blobRefCounts = new Map<string, number>();

function retainKey(key: string) {
  blobRefCounts.set(key, (blobRefCounts.get(key) ?? 0) + 1);
}

function releaseKey(key: string) {
  const next = (blobRefCounts.get(key) ?? 1) - 1;
  if (next <= 0) blobRefCounts.delete(key);
  else blobRefCounts.set(key, next);
}

function putCache(key: string, objUrl: string) {
  const prev = blobCache.get(key);
  if (prev && prev !== objUrl) {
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
}

export function clearVaultAuthedMediaCache(): void {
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
  const isNative = Capacitor.isNativePlatform();
  const ephemeral = Boolean(opts?.ephemeral);
  const [state, setState] = useState<{ src: string | null; failed: boolean }>({ src: null, failed: false });

  useEffect(() => {
    if (!rawUrl || !isNative) {
      setState({ src: rawUrl, failed: false });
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

    const ctrl = new AbortController();
    let createdObjUrl: string | null = null;
    let revokeTimer: number | null = null;
    setState({ src: null, failed: false });

    const revokeNow = () => {
      if (revokeTimer !== null) {
        window.clearTimeout(revokeTimer);
        revokeTimer = null;
      }
      if (createdObjUrl) {
        URL.revokeObjectURL(createdObjUrl);
        createdObjUrl = null;
      }
    };
    const onVis = () => {
      if (ephemeral && document.visibilityState === 'hidden') revokeNow();
    };
    if (ephemeral) document.addEventListener('visibilitychange', onVis);

    void fetch(rawUrl, {
      headers: { Authorization: `Bearer ${getLaunchToken()}` },
      signal: ctrl.signal,
    })
      .then(async (res) => {
        if (!res.ok) throw new Error(`HTTP ${res.status}`);
        const blob = await res.blob();
        if (ctrl.signal.aborted) return;
        const objUrl = URL.createObjectURL(blob);
        if (ephemeral) createdObjUrl = objUrl;
        else putCache(cacheKey, objUrl);
        setState({ src: objUrl, failed: false });
      })
      .catch(() => {
        if (!ctrl.signal.aborted) setState({ src: null, failed: true });
      });

    return () => {
      ctrl.abort();
      if (ephemeral) {
        document.removeEventListener('visibilitychange', onVis);
        if (createdObjUrl) {
          const target = createdObjUrl;
          createdObjUrl = null;
          revokeTimer = window.setTimeout(() => URL.revokeObjectURL(target), 5000);
        }
      } else {
        releaseKey(cacheKey);
      }
    };
  }, [rawUrl, retryKey, isNative, ephemeral]);

  if (!rawUrl) return { src: null, failed: false };
  if (!isNative) return { src: rawUrl, failed: false };
  return state;
}
