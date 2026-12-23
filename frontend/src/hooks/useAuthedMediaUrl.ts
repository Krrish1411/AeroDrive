import { useEffect, useState } from 'react';
import { Capacitor } from '@capacitor/core';
import { getLaunchToken } from '../lib/api';

const MAX_CACHE = 150;
const blobCache = new Map<string, string>();

function putCache(key: string, objUrl: string) {
  if (blobCache.has(key)) blobCache.delete(key);
  blobCache.set(key, objUrl);
  if (blobCache.size > MAX_CACHE) {
    const oldestKey = blobCache.keys().next().value;
    if (oldestKey) {
      const oldVal = blobCache.get(oldestKey);
      if (oldVal) URL.revokeObjectURL(oldVal);
      blobCache.delete(oldestKey);
    }
  }
}

export function useAuthedMediaUrl(rawUrl: string | null, retryKey = 0): { src: string | null; failed: boolean } {
  const isNative = Capacitor.isNativePlatform();
  const [state, setState] = useState<{ src: string | null; failed: boolean }>({ src: null, failed: false });

  useEffect(() => {
    if (!rawUrl || !isNative) {
      setState({ src: rawUrl, failed: false });
      return;
    }
    const cacheKey = `${rawUrl}#${retryKey}`;
    const cached = blobCache.get(cacheKey);
    if (cached) {
      putCache(cacheKey, cached);
      setState({ src: cached, failed: false });
      return;
    }

    const ctrl = new AbortController();
    setState({ src: null, failed: false });

    void fetch(rawUrl, {
      headers: { Authorization: `Bearer ${getLaunchToken()}` },
      signal: ctrl.signal,
    })
      .then(async (res) => {
        if (!res.ok) throw new Error(`HTTP ${res.status}`);
        const blob = await res.blob();
        if (ctrl.signal.aborted) return;
        const objUrl = URL.createObjectURL(blob);
        putCache(cacheKey, objUrl);
        setState({ src: objUrl, failed: false });
      })
      .catch(() => {
        if (!ctrl.signal.aborted) setState({ src: null, failed: true });
      });

    return () => ctrl.abort();
  }, [rawUrl, retryKey, isNative]);

  if (!rawUrl) return { src: null, failed: false };
  if (!isNative) return { src: rawUrl, failed: false };
  return state;
}
