import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { Contrast, Loader2, Maximize2, RefreshCw, ZoomIn, ZoomOut } from 'lucide-react';
import type { PDFDocumentProxy } from 'pdfjs-dist';
import pdfWorkerUrl from 'pdfjs-dist/build/pdf.worker.min.mjs?url';
import { buildStreamUrl, getLaunchToken } from '../../lib/api';
import type { DriveType, NodeDTO } from '../../lib/types';
import { PdfPageCanvas } from './PdfPageCanvas';
import { clampPdfZoom, computePinchAnchor, measureTouchDistance, type PinchAnchor, type PinchOrigin } from './pdfPinchMath';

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
  const [zoomFactor, setZoomFactor] = useState(1);
  const [pinchPreview, setPinchPreview] = useState(1);
  const [pinchOrigin, setPinchOrigin] = useState<PinchOrigin>({ x: 0, y: 0 });
  const zoomRef = useRef(1);
  const pinchPreviewRef = useRef(1);
  const justPinchedRef = useRef(false);
  const pinchStartDistRef = useRef<number | null>(null);
  const pinchStartZoomRef = useRef(1);
  const pinchAnchorRef = useRef<PinchAnchor | null>(null);
  const pendingScrollRef = useRef<PinchAnchor | null>(null);
  const panStartRef = useRef<{ x: number; y: number; sl: number; st: number } | null>(null);
  zoomRef.current = zoomFactor;
  const [containerWidth, setContainerWidth] = useState(680);
  const [invert, setInvert] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [retryKey, setRetryKey] = useState(0);
  const url = streamUrl || buildStreamUrl(drive, node.id);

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

  useEffect(() => {
    let cancelled = false;
    let activeDoc: PDFDocumentProxy | null = null;
    const ctrl = new AbortController();
    setError(null);
    setDoc(null);
    setCurrentPage(1);
    setPageInput('1');
    const loadDoc = async () => {
      try {
        const pdfjs = await import('pdfjs-dist');
        pdfjs.GlobalWorkerOptions.workerSrc = pdfWorkerUrl;
        let loaded: PDFDocumentProxy;
        const token = getLaunchToken();
        const headers: Record<string, string> = token ? { Authorization: `Bearer ${token}` } : {};
        if (node.size_bytes <= 30 * 1024 * 1024) {
          const resp = await fetch(url, { headers, signal: ctrl.signal });
          if (!resp.ok) throw new Error(`Unable to fetch PDF (HTTP ${resp.status})`);
          const buf = await resp.arrayBuffer();
          if (cancelled) return;
          loaded = await pdfjs.getDocument({
            data: new Uint8Array(buf),
            useSystemFonts: true,
          }).promise;
        } else {
          loaded = await pdfjs.getDocument({
            url,
            httpHeaders: headers,
            rangeChunkSize: 65536,
            useSystemFonts: true,
          }).promise;
        }
        if (cancelled) {
          void loaded.destroy();
          return;
        }
        activeDoc = loaded;
        setDoc(loaded);
        setTotalPages(loaded.numPages);
      } catch (err) {
        if (!cancelled) setError(err instanceof Error ? err.message : 'Unable to load PDF');
      }
    };
    void loadDoc();
    return () => {
      cancelled = true;
      ctrl.abort();
      if (activeDoc) void activeDoc.destroy();
    };
  }, [url, node.size_bytes, retryKey]);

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
    el?.scrollIntoView({ behavior: 'smooth', block: 'start' });
  };

  useLayoutEffect(() => {
    const a = pendingScrollRef.current;
    const el = scrollRef.current;
    if (!a || !el) return;
    pendingScrollRef.current = null;
    const maxLeft = Math.max(0, el.scrollWidth - el.clientWidth);
    const maxTop = Math.max(0, el.scrollHeight - el.clientHeight);
    el.scrollLeft = Math.min(maxLeft, Math.max(0, a.rx * el.scrollWidth - a.midX));
    el.scrollTop = Math.min(maxTop, Math.max(0, a.ry * el.scrollHeight - a.midY));
  }, [zoomFactor]);

  useEffect(() => {
    const el = scrollRef.current;
    if (!el) return;
    const onTouchStart = (e: TouchEvent) => {
      if (e.touches.length !== 2) return;
      panStartRef.current = null;
      justPinchedRef.current = true;
      pinchStartDistRef.current = measureTouchDistance(e.touches as unknown as React.TouchList);
      pinchStartZoomRef.current = zoomRef.current;
      const { anchor, origin } = computePinchAnchor(e.touches as unknown as React.TouchList, el);
      pinchAnchorRef.current = anchor;
      setPinchOrigin(origin);
    };
    const onTouchMove = (e: TouchEvent) => {
      if (e.touches.length === 2 && pinchStartDistRef.current) {
        e.preventDefault();
        const ratio = measureTouchDistance(e.touches as unknown as React.TouchList) / pinchStartDistRef.current;
        const nextPreview = clampPdfZoom(pinchStartZoomRef.current * ratio) / pinchStartZoomRef.current;
        pinchPreviewRef.current = nextPreview;
        setPinchPreview(nextPreview);
      } else if (justPinchedRef.current && e.touches.length === 1) {
        e.preventDefault();
      }
    };
    const onTouchEnd = (e: TouchEvent) => {
      if (pinchStartDistRef.current && e.touches.length < 2) {
        const committed = clampPdfZoom(+(pinchStartZoomRef.current * pinchPreviewRef.current).toFixed(2));
        pinchStartDistRef.current = null;
        pinchPreviewRef.current = 1;
        pendingScrollRef.current = pinchAnchorRef.current;
        pinchAnchorRef.current = null;
        setPinchPreview(1);
        setZoomFactor(committed);
      }
      if (e.touches.length === 0) justPinchedRef.current = false;
    };
    el.addEventListener('touchstart', onTouchStart, { passive: false });
    el.addEventListener('touchmove', onTouchMove, { passive: false });
    el.addEventListener('touchend', onTouchEnd, { passive: true });
    el.addEventListener('touchcancel', onTouchEnd, { passive: true });
    return () => {
      el.removeEventListener('touchstart', onTouchStart);
      el.removeEventListener('touchmove', onTouchMove);
      el.removeEventListener('touchend', onTouchEnd);
      el.removeEventListener('touchcancel', onTouchEnd);
    };
  }, [doc]);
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
            className="w-11 min-h-[30px] px-1.5 text-center rounded-md bg-elevated border border-[var(--border-subtle)] text-xs text-ink"
          />
          <span className="text-ink-2">/ {totalPages || '–'}</span>
        </form>

        <div className="flex items-center gap-1">
          <button
            type="button"
            aria-label="Zoom out"
            onClick={() => setZoomFactor((z) => Math.max(0.75, +(z - 0.25).toFixed(2)))}
            className="min-h-[32px] min-w-[32px] rounded-lg bg-elevated hover:bg-hover inline-flex items-center justify-center text-ink"
          >
            <ZoomOut className="w-3.5 h-3.5" />
          </button>
          <button
            type="button"
            onClick={() => setZoomFactor(1)}
            className="min-h-[32px] px-2 rounded-lg bg-elevated hover:bg-hover text-[11px] font-mono tabular-nums text-ink inline-flex items-center gap-1"
          >
            <Maximize2 className="w-3 h-3" /> {zoomFactor === 1 ? 'Fit' : `${Math.round(zoomFactor * 100)}%`}
          </button>
          <button
            type="button"
            aria-label="Zoom in"
            onClick={() => setZoomFactor((z) => Math.min(2.5, +(z + 0.25).toFixed(2)))}
            className="min-h-[32px] min-w-[32px] rounded-lg bg-elevated hover:bg-hover inline-flex items-center justify-center text-ink"
          >
            <ZoomIn className="w-3.5 h-3.5" />
          </button>
          <button
            type="button"
            onClick={() => setInvert((v) => !v)}
            className={`min-h-[32px] px-2.5 rounded-lg text-xs inline-flex items-center gap-1 ${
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
        style={{ touchAction: 'pan-x pan-y' }}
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
          <div className="py-12 flex flex-col items-center gap-2 text-xs text-ink-muted">
            <Loader2 className="w-5 h-5 animate-spin text-drive" />
            <span>Loading PDF...</span>
          </div>
        ) : (
          <div
            style={pinchPreview !== 1 ? { transform: `scale(${pinchPreview})`, transformOrigin: `${pinchOrigin.x}px ${pinchOrigin.y}px`, willChange: 'transform' } : undefined}
            className="min-w-fit space-y-4"
          >
            {Array.from({ length: totalPages }, (_, i) => i + 1).map((p) => (
              <div key={p} data-pdf-page={p} className="w-fit min-w-full">
                <PdfPageCanvas
                  doc={doc}
                  pageNumber={p}
                  containerWidth={containerWidth}
                  zoomFactor={zoomFactor}
                  invert={invert}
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
