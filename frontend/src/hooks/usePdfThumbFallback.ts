import { useEffect, useState } from 'react';
import { Capacitor } from '@capacitor/core';
import { buildAuthedStreamPath, getLaunchToken } from '../lib/api';
import type { DriveType, NodeDTO } from '../lib/types';

const MAX_PDF_FALLBACK_BYTES = Capacitor.isNativePlatform() ? 6 * 1024 * 1024 : 15 * 1024 * 1024;
const MAX_LRU_ENTRIES = 40;
const MAX_QUEUE_ENTRIES = 32;
const FAILED_TTL_MS = 60_000;
const MAX_FAILED_KEYS = 200;

const lruCache = new Map<string, string>();
const lruRefCounts = new Map<string, number>();
const failedKeys = new Map<string, number>();
const queue: Array<{ signal: AbortSignal; run: () => Promise<void> }> = [];
let activeCount = 0;

function retainLru(key: string): void {
  lruRefCounts.set(key, (lruRefCounts.get(key) ?? 0) + 1);
}

function releaseLru(key: string): void {
  const next = (lruRefCounts.get(key) ?? 1) - 1;
  if (next <= 0) lruRefCounts.delete(key);
  else lruRefCounts.set(key, next);
}

function markFailed(key: string): void {
  const now = Date.now();
  if (failedKeys.has(key)) failedKeys.delete(key);
  failedKeys.set(key, now + FAILED_TTL_MS);
  while (failedKeys.size > MAX_FAILED_KEYS) {
    const oldest = failedKeys.keys().next().value;
    if (!oldest) break;
    failedKeys.delete(oldest);
  }
}

function isFailed(key: string): boolean {
  const exp = failedKeys.get(key);
  if (exp === undefined) return false;
  if (Date.now() >= exp) {
    failedKeys.delete(key);
    return false;
  }
  return true;
}

function putLru(key: string, url: string): void {
  if (lruCache.has(key)) lruCache.delete(key);
  lruCache.set(key, url);
  if (lruCache.size > MAX_LRU_ENTRIES) {
    for (const [candidate, oldUrl] of lruCache) {
      if (candidate !== key && (lruRefCounts.get(candidate) ?? 0) === 0) {
        URL.revokeObjectURL(oldUrl);
        lruCache.delete(candidate);
        if (lruCache.size <= MAX_LRU_ENTRIES) break;
      }
    }
  }
}

export function clearVaultPdfThumbFallbacks(): void {
  for (const [k, url] of Array.from(lruCache.entries())) {
    if (k.startsWith('vault:')) {
      URL.revokeObjectURL(url);
      lruCache.delete(k);
      lruRefCounts.delete(k);
    }
  }
  for (const k of Array.from(failedKeys.keys())) {
    if (k.startsWith('vault:')) failedKeys.delete(k);
  }
}
if (typeof window !== 'undefined') {
  const onVaultLocked = () => clearVaultPdfThumbFallbacks();
  const onOnline = () => { failedKeys.clear(); };
  const g = globalThis as { __aeroPdfThumbListeners?: boolean };
  if (!g.__aeroPdfThumbListeners) {
    g.__aeroPdfThumbListeners = true;
    window.addEventListener('aerodrive:vault-locked', onVaultLocked);
    window.addEventListener('online', onOnline);
    import.meta.hot?.dispose(() => {
      window.removeEventListener('aerodrive:vault-locked', onVaultLocked);
      window.removeEventListener('online', onOnline);
      g.__aeroPdfThumbListeners = false;
    });
  }
}

function enqueue(signal: AbortSignal, run: () => Promise<void>): void {
  // Prune aborted entries and enforce max queue cap
  for (let i = queue.length - 1; i >= 0; i--) {
    if (queue[i].signal.aborted) queue.splice(i, 1);
  }
  while (queue.length >= MAX_QUEUE_ENTRIES) {
    queue.shift();
  }
  queue.push({ signal, run });
  pump();
}

function pump(): void {
  while (activeCount < 1 && queue.length > 0) {
    const next = queue.shift();
    if (!next || next.signal.aborted) continue;
    activeCount++;
    void next.run().finally(() => {
      activeCount--;
      pump();
    });
    return;
  }
}

async function renderPdfPage1(drive: DriveType, nodeId: string, signal: AbortSignal): Promise<string | null> {
  const token = getLaunchToken();
  const res = await fetch(buildAuthedStreamPath(drive, nodeId), {
    headers: token ? { Authorization: `Bearer ${token}` } : undefined,
    signal,
  });
  if (!res.ok) return null;
  let bytes: Uint8Array | null = null;
  bytes = new Uint8Array(await res.arrayBuffer());
  if (signal.aborted || bytes.byteLength === 0) {
    bytes.fill(0);
    return null;
  }

  const [pdfjs, workerMod] = await Promise.all([
    import('pdfjs-dist'),
    import('pdfjs-dist/build/pdf.worker.min.mjs?url'),
  ]);
  pdfjs.GlobalWorkerOptions.workerSrc = workerMod.default;
  const loadingTask = pdfjs.getDocument({ data: bytes, useSystemFonts: true });
  let doc: { destroy: () => Promise<void> } | null = null;
  const canvas = document.createElement('canvas');
  let page: { cleanup?: () => void } | null = null;
  let activeRenderTask: { cancel?: () => void } | null = null;
  const onAbortRender = () => {
    try { activeRenderTask?.cancel?.(); } catch { /* ignore */ }
  };
  signal.addEventListener('abort', onAbortRender, { once: true });
  try {
    const loaded = await loadingTask.promise;
    doc = loaded;
    if (signal.aborted) return null;
    const loadedPage = await loaded.getPage(1);
    page = loadedPage;
    const baseVp = loadedPage.getViewport({ scale: 1 });
    const scale = Math.max(0.2, Math.min(360 / Math.max(1, baseVp.width), 500 / Math.max(1, baseVp.height)));
    const vp = loadedPage.getViewport({ scale });
    canvas.width = Math.max(1, Math.round(vp.width));
    canvas.height = Math.max(1, Math.round(vp.height));
    const ctx = canvas.getContext('2d');
    if (!ctx) return null;
    ctx.fillStyle = '#ffffff';
    ctx.fillRect(0, 0, canvas.width, canvas.height);
    const renderTask = loadedPage.render({ canvasContext: ctx, viewport: vp, canvas });
    activeRenderTask = renderTask;
    await renderTask.promise;
    const blob = await new Promise<Blob | null>((resolve) =>
      canvas.toBlob((b) => (b ? resolve(b) : canvas.toBlob((jb) => resolve(jb), 'image/jpeg', 0.8)), 'image/webp', 0.8)
    );
    return blob ? URL.createObjectURL(blob) : null;
  } finally {
    signal.removeEventListener('abort', onAbortRender);
    activeRenderTask = null;
    try { page?.cleanup?.(); } catch { /* ignore */ }
    canvas.width = 0;
    canvas.height = 0;
    if (bytes) {
      bytes.fill(0);
      bytes = null;
    }
    if (doc) void doc.destroy().catch(() => undefined);
    void loadingTask.destroy().catch(() => undefined);
  }
}

export function usePdfThumbFallback(enabled: boolean, drive: DriveType, node: NodeDTO, cacheKey: string): string | null {
  const fullKey = `${drive}:${node.id}:${cacheKey}`;
  const isPdf = node.mime_type === 'application/pdf' || /\.pdf$/i.test(node.name);
  const canRun = enabled && drive !== 'vault' && isPdf && node.size_bytes > 0 && node.size_bytes <= MAX_PDF_FALLBACK_BYTES;
  const [src, setSrc] = useState<string | null>(() => (canRun ? (lruCache.get(fullKey) ?? null) : null));

  useEffect(() => {
    if (!canRun) { setSrc(null); return; }
    retainLru(fullKey);
    const hit = lruCache.get(fullKey);
    if (hit) {
      setSrc(hit);
      return () => { releaseLru(fullKey); };
    }
    if (isFailed(fullKey)) {
      return () => { releaseLru(fullKey); };
    }
    const ac = new AbortController();
    enqueue(ac.signal, async () => {
      if (ac.signal.aborted || lruCache.has(fullKey)) return;
      try {
        const url = await renderPdfPage1(drive, node.id, ac.signal);
        if (url && !ac.signal.aborted) { putLru(fullKey, url); setSrc(url); }
        else if (url) URL.revokeObjectURL(url);
        else markFailed(fullKey);
      } catch {
        if (!ac.signal.aborted) markFailed(fullKey);
      }
    });
    return () => {
      ac.abort();
      releaseLru(fullKey);
    };
  }, [canRun, drive, node.id, fullKey]);

  return canRun ? (lruCache.get(fullKey) ?? src) : null;
}
