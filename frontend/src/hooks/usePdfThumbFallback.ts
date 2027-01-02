import { useEffect, useState } from 'react';
import { buildStreamUrl, getLaunchToken } from '../lib/api';
import type { DriveType, NodeDTO } from '../lib/types';

const MAX_PDF_FALLBACK_BYTES = 15 * 1024 * 1024;
const MAX_LRU_ENTRIES = 40;
const FAILED_TTL_MS = 60_000;
const MAX_FAILED_KEYS = 200;

const lruCache = new Map<string, string>();
const failedKeys = new Map<string, number>();
const queue: Array<() => Promise<void>> = [];
let activeCount = 0;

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
  while (lruCache.size > MAX_LRU_ENTRIES) {
    const oldest = lruCache.keys().next().value;
    if (!oldest) break;
    const oldUrl = lruCache.get(oldest);
    if (oldUrl) URL.revokeObjectURL(oldUrl);
    lruCache.delete(oldest);
  }
}

export function clearVaultPdfThumbFallbacks(): void {
  for (const [k, url] of Array.from(lruCache.entries())) {
    if (k.startsWith('vault:')) {
      URL.revokeObjectURL(url);
      lruCache.delete(k);
    }
  }
  for (const k of Array.from(failedKeys.keys())) {
    if (k.startsWith('vault:')) failedKeys.delete(k);
  }
}
if (typeof window !== 'undefined') {
  window.addEventListener('aerodrive:vault-locked', clearVaultPdfThumbFallbacks);
  window.addEventListener('online', () => { failedKeys.clear(); });
}

function enqueue(job: () => Promise<void>): void {
  queue.push(job);
  pump();
}

function pump(): void {
  if (activeCount >= 1 || queue.length === 0) return;
  const next = queue.shift();
  if (!next) return;
  activeCount++;
  void next().finally(() => {
    activeCount--;
    pump();
  });
}

async function renderPdfPage1(drive: DriveType, nodeId: string, signal: AbortSignal): Promise<string | null> {
  const token = getLaunchToken();
  const res = await fetch(buildStreamUrl(drive, nodeId), {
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
  try {
    const loaded = await loadingTask.promise;
    doc = loaded;
    if (signal.aborted) return null;
    const page = await loaded.getPage(1);
    const baseVp = page.getViewport({ scale: 1 });
    const scale = Math.max(0.2, Math.min(360 / Math.max(1, baseVp.width), 500 / Math.max(1, baseVp.height)));
    const vp = page.getViewport({ scale });
    canvas.width = Math.max(1, Math.round(vp.width));
    canvas.height = Math.max(1, Math.round(vp.height));
    const ctx = canvas.getContext('2d');
    if (!ctx) return null;
    ctx.fillStyle = '#ffffff';
    ctx.fillRect(0, 0, canvas.width, canvas.height);
    await page.render({ canvasContext: ctx, viewport: vp, canvas }).promise;
    const blob = await new Promise<Blob | null>((resolve) =>
      canvas.toBlob((b) => (b ? resolve(b) : canvas.toBlob((jb) => resolve(jb), 'image/jpeg', 0.8)), 'image/webp', 0.8)
    );
    return blob ? URL.createObjectURL(blob) : null;
  } finally {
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
    const hit = lruCache.get(fullKey);
    if (hit) { setSrc(hit); return; }
    if (isFailed(fullKey)) return;
    const ac = new AbortController();
    enqueue(async () => {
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
    return () => { ac.abort(); };
  }, [canRun, drive, node.id, fullKey]);

  return canRun ? (lruCache.get(fullKey) ?? src) : null;
}
