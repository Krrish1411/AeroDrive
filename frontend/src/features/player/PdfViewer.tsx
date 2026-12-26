import { useCallback, useEffect, useRef, useState } from 'react';
import { Contrast, Maximize2, ZoomIn, ZoomOut } from 'lucide-react';
import type { PDFDocumentProxy } from 'pdfjs-dist';
import pdfWorkerUrl from 'pdfjs-dist/build/pdf.worker.min.mjs?url';
import { buildStreamUrl } from '../../lib/api';
import type { DriveType, NodeDTO } from '../../lib/types';
import { PdfPageCanvas } from './PdfPageCanvas';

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
  const [containerWidth, setContainerWidth] = useState(680);
  const [invert, setInvert] = useState(false);
  const [error, setError] = useState<string | null>(null);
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
    setError(null);
    setDoc(null);
    setCurrentPage(1);
    setPageInput('1');
    const loadDoc = async () => {
      try {
        const pdfjs = await import('pdfjs-dist');
        pdfjs.GlobalWorkerOptions.workerSrc = pdfWorkerUrl;
        const loaded = await pdfjs.getDocument({ url, rangeChunkSize: 65536 }).promise;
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
      if (activeDoc) void activeDoc.destroy();
    };
  }, [url]);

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

  return (
    <div className="flex flex-col h-full min-h-[60vh]">
      <div className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 bg-surface border-b border-[var(--border-subtle)] sticky top-0 z-20">
        <form
          onSubmit={(e) => {
            e.preventDefault();
            jumpToPage(pageInput);
          }}
          className="flex items-center gap-1.5 text-xs font-mono tabular-nums text-ink"
        >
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
        className="flex-1 overflow-auto p-3 bg-canvas space-y-4"
      >
        {error ? (
          <p className="text-xs text-danger py-8 text-center">{error}</p>
        ) : !doc ? (
          <p className="text-xs text-ink-muted py-12 text-center">Loading PDF...</p>
        ) : (
          Array.from({ length: totalPages }, (_, i) => i + 1).map((p) => (
            <div key={p} data-pdf-page={p} className="flex justify-center">
              <PdfPageCanvas
                doc={doc}
                pageNumber={p}
                containerWidth={containerWidth}
                zoomFactor={zoomFactor}
                invert={invert}
                onVisible={handleVisible}
              />
            </div>
          ))
        )}
      </div>
    </div>
  );
}
