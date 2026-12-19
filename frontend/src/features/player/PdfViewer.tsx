import { useEffect, useRef, useState } from 'react';
import { ChevronLeft, ChevronRight, Contrast } from 'lucide-react';
import { buildStreamUrl } from '../../lib/api';
import type { DriveType, NodeDTO } from '../../lib/types';

interface PdfViewerProps {
  node: NodeDTO;
  drive: DriveType;
}

export function PdfViewer({ node, drive }: PdfViewerProps) {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const [pageNum, setPageNum] = useState(1);
  const [totalPages, setTotalPages] = useState(1);
  const [invert, setInvert] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const url = buildStreamUrl(drive, node.id);

  useEffect(() => {
    let cancelled = false;
    const render = async () => {
      try {
        const pdfjs = await import('pdfjs-dist');
        pdfjs.GlobalWorkerOptions.workerSrc = `https://cdn.jsdelivr.net/npm/pdfjs-dist@${pdfjs.version}/build/pdf.worker.min.mjs`;
        const doc = await pdfjs.getDocument({ url, rangeChunkSize: 65536 }).promise;
        if (cancelled) return;
        setTotalPages(doc.numPages);
        const safePage = Math.min(Math.max(1, pageNum), doc.numPages);
        const page = await doc.getPage(safePage);
        const viewport = page.getViewport({ scale: 1.35 });
        const canvas = canvasRef.current;
        if (!canvas || cancelled) return;
        const ctx = canvas.getContext('2d');
        if (!ctx) return;
        canvas.width = viewport.width;
        canvas.height = viewport.height;
        await page.render({ canvas, canvasContext: ctx, viewport }).promise;
      } catch (err) {
        if (!cancelled) setError(err instanceof Error ? err.message : 'Unable to render PDF');
      }
    };
    void render();
    return () => {
      cancelled = true;
    };
  }, [url, pageNum]);

  return (
    <div className="flex flex-col">
      <div className="flex items-center justify-between px-4 py-2 bg-surface border-b border-[var(--border-subtle)]">
        <div className="flex items-center gap-2">
          <button
            type="button"
            disabled={pageNum <= 1}
            onClick={() => setPageNum((p) => Math.max(1, p - 1))}
            className="min-h-[34px] min-w-[34px] rounded-lg bg-elevated inline-flex items-center justify-center disabled:opacity-40"
          >
            <ChevronLeft className="w-4 h-4" />
          </button>
          <span className="text-xs font-mono tabular-nums text-ink">
            {pageNum} / {totalPages}
          </span>
          <button
            type="button"
            disabled={pageNum >= totalPages}
            onClick={() => setPageNum((p) => Math.min(totalPages, p + 1))}
            className="min-h-[34px] min-w-[34px] rounded-lg bg-elevated inline-flex items-center justify-center disabled:opacity-40"
          >
            <ChevronRight className="w-4 h-4" />
          </button>
        </div>

        <button
          type="button"
          onClick={() => setInvert((v) => !v)}
          className="min-h-[34px] px-2.5 rounded-lg bg-elevated text-xs text-ink inline-flex items-center gap-1.5"
        >
          <Contrast className="w-3.5 h-3.5" /> Invert
        </button>
      </div>

      <div className="overflow-auto max-h-[70vh] p-4 flex justify-center bg-canvas">
        {error ? (
          <p className="text-xs text-danger py-8">{error}</p>
        ) : (
          <canvas
            ref={canvasRef}
            className={`max-w-full rounded-lg shadow-lg ${invert ? 'invert hue-rotate-180' : ''}`}
          />
        )}
      </div>
    </div>
  );
}
