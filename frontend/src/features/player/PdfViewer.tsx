import { useCallback, useEffect, useRef, useState } from 'react';
import { Contrast, Loader2, Maximize2, RefreshCw, ZoomIn, ZoomOut } from 'lucide-react';
import type { PDFDocumentProxy } from 'pdfjs-dist';
import pdfWorkerUrl from 'pdfjs-dist/build/pdf.worker.min.mjs?url';
import { formatBytes } from '../../lib/api';
import { formatUserError } from '../../lib/formatUserError';
import { scrollIntoViewRespectingMotion } from '../../lib/scrollIntoViewRespectingMotion';
import { buildTicketedStreamUrl, fetchStreamTicket } from '../../lib/streamTickets';
import type { DriveType, NodeDTO } from '../../lib/types';
import { PdfPageCanvas } from './PdfPageCanvas';
import { usePdfPinchZoom } from './usePdfPinchZoom';

interface PdfViewerProps {
  node: NodeDTO;
  drive: DriveType;
  streamUrl?: string;
}

export function PdfViewer({ node, drive, streamUrl }: PdfViewerProps) {
  const scrollRef = useRef<HTMLDivElement | null>(null);
  const [doc, setDoc] = useState<PDFDocumentProxy | null>(null);
  const [totalPages, setTotalPages] = useState(0);
  const [currentPage, setCurrentPage] = useState(1);
  const [pageInput, setPageInput] = useState('1');
  const { zoomFactor, setZoomFactor, isPinching, pinchStyle } = usePdfPinchZoom(scrollRef, doc);
  const panStartRef = useRef<{ x: number; y: number; sl: number; st: number } | null>(null);
  const [containerWidth, setContainerWidth] = useState(680);
  const [invert, setInvert] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [loadProgress, setLoadProgress] = useState<{ loaded: number; total: number } | null>(null);
  const [retryKey, setRetryKey] = useState(0);
  const vaultBufRef = useRef<Uint8Array | null>(null);
  void streamUrl;

  useEffect(() => {
    const el = scrollRef.current;
    if (!el) return;
    const ro = new ResizeObserver((entries) => {
      const w = entries[0]?.contentRect.width;
      if (w && w > 0) setContainerWidth(Math.floor(w));
    });
    ro.observe(el);
    setContainerWidth(Math.floor(el.clientWidth || 680));
    return () => ro.disconnect();
  }, []);

  const docNodeId = node.id;

  useEffect(() => {
    let cancelled = false;
    let activeDoc: PDFDocumentProxy | null = null;
    let loadingTask: { destroy: () => Promise<void> } | null = null;
    const ctrl = new AbortController();
    const zeroVaultBuf = () => {
      if (vaultBufRef.current && vaultBufRef.current.byteLength > 0) {
        vaultBufRef.current.fill(0);
      }
      vaultBufRef.current = null;
    };
    setError(null); setDoc(null); setLoadProgress(null); setCurrentPage(1); setPageInput('1');
    const isMobile = typeof window !== 'undefined' && window.innerWidth < 768;
    const fullBufThreshold = isMobile ? 5 * 1024 * 1024 : 30 * 1024 * 1024;
    const loadDoc = async () => {
      try {
        const pdfjs = await import('pdfjs-dist');
        pdfjs.GlobalWorkerOptions.workerSrc = pdfWorkerUrl;
        const openWithTicket = async (forceRefresh: boolean): Promise<PDFDocumentProxy> => {
          const ticket = await fetchStreamTicket(drive, docNodeId, 'inline', forceRefresh);
          const ticketUrl = buildTicketedStreamUrl(drive, docNodeId, ticket);
          if (node.size_bytes <= fullBufThreshold) {
            const resp = await fetch(ticketUrl, { signal: ctrl.signal });
            if ((resp.status === 401 || resp.status === 403) && !forceRefresh) return openWithTicket(true);
            if (!resp.ok) throw new Error(`Unable to fetch PDF (HTTP ${resp.status})`);
            const total = Number(resp.headers.get('Content-Length') || node.size_bytes || 0);
            let data: Uint8Array;
            if (resp.body) {
              const reader = resp.body.getReader();
              const chunks: Uint8Array[] = [];
              let loaded = 0;
              while (true) {
                const { done, value } = await reader.read();
                if (done) break;
                if (value) { chunks.push(value); loaded += value.byteLength; if (!cancelled) setLoadProgress({ loaded, total }); }
              }
              data = new Uint8Array(loaded);
              let off = 0;
              for (const c of chunks) { data.set(c, off); off += c.byteLength; c.fill(0); }
            } else { data = new Uint8Array(await resp.arrayBuffer()); }
            if (drive === 'vault') vaultBufRef.current = data;
            if (cancelled) { zeroVaultBuf(); throw new DOMException('Aborted', 'AbortError'); }
            const workerData = drive === 'vault' ? data.slice() : data;
            const task = pdfjs.getDocument({
              data: workerData,
              useSystemFonts: true,
              disableAutoFetch: drive === 'vault',
              disableStream: drive === 'vault',
            });
            if (drive === 'vault') zeroVaultBuf();
            loadingTask = task;
            return task.promise;
          }
          const task = pdfjs.getDocument({
            url: ticketUrl,
            rangeChunkSize: drive === 'vault' ? 262144 : 65536,
            useSystemFonts: true,
            disableAutoFetch: drive === 'vault',
            disableStream: drive === 'vault',
          });
          loadingTask = task;
          task.onProgress = (p: { loaded: number; total: number }) => { if (!cancelled) setLoadProgress({ loaded: p.loaded, total: p.total || node.size_bytes }); };
          return task.promise;
        };
        let loaded: PDFDocumentProxy;
        try { loaded = await openWithTicket(false); } catch (firstErr) {
          const status = (firstErr as { status?: number })?.status;
          if (!cancelled && (status === 401 || status === 403)) loaded = await openWithTicket(true);
          else throw firstErr;
        }
        if (cancelled) { void loaded.destroy(); zeroVaultBuf(); return; }
        activeDoc = loaded; setDoc(loaded); setTotalPages(loaded.numPages);
      } catch (err) {
        zeroVaultBuf();
        if (!cancelled) setError(formatUserError(err, 'Unable to load PDF'));
      }
    };
    void loadDoc();
    return () => {
      cancelled = true; ctrl.abort(); zeroVaultBuf();
      if (loadingTask) void loadingTask.destroy().catch(() => undefined);
      if (activeDoc) void activeDoc.destroy();
    };
  }, [drive, docNodeId, node.size_bytes, retryKey]);

  const observerCallbacksRef = useRef(new WeakMap<Element, (ent: IntersectionObserverEntry) => void>());
  const sharedObserverRef = useRef<IntersectionObserver | null>(null);
  useEffect(() => {
    const io = new IntersectionObserver(
      (entries) => {
        for (const ent of entries) {
          observerCallbacksRef.current.get(ent.target)?.(ent);
        }
      },
      { rootMargin: '900px 0px', threshold: [0, 0.35] }
    );
    sharedObserverRef.current = io;
    return () => {
      io.disconnect();
      sharedObserverRef.current = null;
    };
  }, []);
  const registerObserver = useCallback((el: Element, cb: (ent: IntersectionObserverEntry) => void) => {
    observerCallbacksRef.current.set(el, cb);
    sharedObserverRef.current?.observe(el);
    return () => {
      observerCallbacksRef.current.delete(el);
      sharedObserverRef.current?.unobserve(el);
    };
  }, []);

  const handleVisible = useCallback((p: number) => {
    setCurrentPage(p);
    setPageInput(String(p));
  }, []);

  const jumpToPage = (raw: string) => {
    const n = parseInt(raw, 10);
    if (!Number.isFinite(n) || !doc) return;
    const clamped = Math.min(Math.max(1, n), doc.numPages);
    setCurrentPage(clamped);
    setPageInput(String(clamped));
    const el = scrollRef.current?.querySelector(`[data-pdf-page="${clamped}"]`);
    scrollIntoViewRespectingMotion(el, { behavior: 'smooth', block: 'start' });
  };

  const handleMouseDown = (e: React.MouseEvent) => {
    const el = scrollRef.current;
    if (e.button !== 0 || zoomFactor <= 1 || !el) return;
    panStartRef.current = { x: e.clientX, y: e.clientY, sl: el.scrollLeft, st: el.scrollTop };
  };
  const handleMouseMove = (e: React.MouseEvent) => {
    const el = scrollRef.current;
    if (!panStartRef.current || zoomFactor <= 1 || !el) return;
    e.preventDefault();
    el.scrollLeft = panStartRef.current.sl - (e.clientX - panStartRef.current.x);
    el.scrollTop = panStartRef.current.st - (e.clientY - panStartRef.current.y);
  };
  const handleMouseUp = () => { panStartRef.current = null; };

  return (
    <div className="flex flex-col h-full min-h-0">
      <div className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 bg-surface border-b border-[var(--border-subtle)] sticky top-0 z-20">
        <form onSubmit={(e) => { e.preventDefault(); jumpToPage(pageInput); }} className="flex items-center gap-1.5 text-xs font-mono tabular-nums text-ink">
          <span className="text-ink-2">Page</span>
          <input
            aria-label="Jump to page"
            value={pageInput}
            onChange={(e) => setPageInput(e.target.value)}
            onBlur={() => jumpToPage(pageInput)}
            className="w-11 min-h-[44px] md:min-h-[30px] px-1.5 text-center rounded-md bg-elevated border border-[var(--border-subtle)] text-xs text-ink"
          />
          <span className="text-ink-2">/ {totalPages || '–'}</span>
        </form>

        <div className="flex items-center gap-2 md:gap-1">
          <button
            type="button"
            aria-label="Zoom out"
            onClick={() => setZoomFactor((z) => Math.max(0.75, +(z - 0.25).toFixed(2)))}
            className="min-h-[44px] min-w-[44px] md:min-h-[32px] md:min-w-[32px] rounded-lg bg-elevated hover:bg-hover inline-flex items-center justify-center text-ink"
          >
            <ZoomOut className="w-3.5 h-3.5" />
          </button>
          <button
            type="button"
            onClick={() => setZoomFactor(1)}
            className="min-h-[44px] md:min-h-[32px] px-2 rounded-lg bg-elevated hover:bg-hover text-[11px] font-mono tabular-nums text-ink inline-flex items-center gap-1"
          >
            <Maximize2 className="w-3 h-3" /> {zoomFactor === 1 ? 'Fit' : `${Math.round(zoomFactor * 100)}%`}
          </button>
          <button
            type="button"
            aria-label="Zoom in"
            onClick={() => setZoomFactor((z) => Math.min(4.0, +(z + 0.25).toFixed(2)))}
            className="min-h-[44px] min-w-[44px] md:min-h-[32px] md:min-w-[32px] rounded-lg bg-elevated hover:bg-hover inline-flex items-center justify-center text-ink"
          >
            <ZoomIn className="w-3.5 h-3.5" />
          </button>
          <button
            type="button"
            onClick={() => setInvert((v) => !v)}
            className={`min-h-[44px] md:min-h-[32px] px-2.5 rounded-lg text-xs inline-flex items-center gap-1 ${
              invert ? 'bg-drive text-canvas font-semibold' : 'bg-elevated text-ink hover:bg-hover'
            }`}
          >
            <Contrast className="w-3.5 h-3.5" /> Invert
          </button>
        </div>
      </div>

      <div
        ref={scrollRef}
        data-current-page={currentPage}
        onMouseDown={handleMouseDown}
        onMouseMove={handleMouseMove}
        onMouseUp={handleMouseUp}
        onMouseLeave={handleMouseUp}
        style={{ touchAction: zoomFactor > 1 ? 'pan-x pan-y' : 'pan-y' }}
        className={`flex-1 overflow-auto p-3 pb-20 bg-canvas space-y-4 ${zoomFactor > 1 ? 'cursor-grab active:cursor-grabbing' : ''}`}
      >
        {error ? (
          <div className="py-12 flex flex-col items-center gap-3 text-center">
            <p className="text-xs text-danger">{error}</p>
            <button
              type="button"
              onClick={() => setRetryKey((k) => k + 1)}
              className="min-h-[36px] px-3.5 rounded-lg bg-drive text-canvas text-xs font-semibold inline-flex items-center gap-1.5"
            >
              <RefreshCw className="w-3.5 h-3.5" /> Retry PDF
            </button>
          </div>
        ) : !doc ? (
          <div className="py-12 flex flex-col items-center gap-2 text-xs text-ink-muted tabular-nums">
            <Loader2 className="w-5 h-5 animate-spin text-drive" />
            <span>
              {loadProgress && loadProgress.total > 0
                ? `Loading PDF... ${Math.min(100, Math.round((loadProgress.loaded / loadProgress.total) * 100))}% (${formatBytes(loadProgress.loaded)} / ${formatBytes(loadProgress.total)})`
                : 'Loading PDF...'}
            </span>
          </div>
        ) : (
          <div style={pinchStyle} className="min-w-fit space-y-4">
            {Array.from({ length: totalPages }, (_, i) => i + 1).map((p) => (
              <div key={p} data-pdf-page={p} className="w-fit min-w-full">
                <PdfPageCanvas
                  doc={doc}
                  pageNumber={p}
                  containerWidth={containerWidth}
                  zoomFactor={zoomFactor}
                  invert={invert}
                  isPinching={isPinching}
                  registerObserver={registerObserver}
                  onVisible={handleVisible}
                />
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}
