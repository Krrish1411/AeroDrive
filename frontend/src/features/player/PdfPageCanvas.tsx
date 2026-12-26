import { useEffect, useRef, useState } from 'react';
import type { PDFDocumentProxy } from 'pdfjs-dist';

interface PdfPageCanvasProps {
  doc: PDFDocumentProxy;
  pageNumber: number;
  containerWidth: number;
  zoomFactor: number;
  invert: boolean;
  onVisible?: (pageNumber: number) => void;
}

export function PdfPageCanvas({
  doc,
  pageNumber,
  containerWidth,
  zoomFactor,
  invert,
  onVisible,
}: PdfPageCanvasProps) {
  const wrapRef = useRef<HTMLDivElement | null>(null);
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const [inView, setInView] = useState(pageNumber <= 2);
  const [dims, setDims] = useState<{ w: number; h: number }>({ w: Math.max(280, containerWidth - 24), h: 420 });

  useEffect(() => {
    const el = wrapRef.current;
    if (!el) return;
    const io = new IntersectionObserver(
      (entries) => {
        const ent = entries[0];
        if (!ent) return;
        if (ent.isIntersecting) {
          setInView(true);
          if (ent.intersectionRatio >= 0.35) onVisible?.(pageNumber);
        }
      },
      { rootMargin: '600px 0px', threshold: [0, 0.35] }
    );
    io.observe(el);
    return () => io.disconnect();
  }, [pageNumber, onVisible]);

  useEffect(() => {
    if (!inView || containerWidth <= 0) return;
    let cancelled = false;
    let renderTask: { cancel?: () => void; promise: Promise<void> } | null = null;

    const render = async () => {
      try {
        const page = await doc.getPage(pageNumber);
        if (cancelled) return;
        const base = page.getViewport({ scale: 1 });
        const avail = Math.max(240, containerWidth - 24);
        const fitScale = Math.min(2.5, Math.max(0.35, avail / base.width));
        const cssScale = fitScale * zoomFactor;
        const dpr = Math.min(window.devicePixelRatio || 1, 2);

        const cssVp = page.getViewport({ scale: cssScale });
        const drawVp = page.getViewport({ scale: cssScale * dpr });
        setDims({ w: Math.round(cssVp.width), h: Math.round(cssVp.height) });

        const canvas = canvasRef.current;
        if (!canvas || cancelled) return;
        const ctx = canvas.getContext('2d');
        if (!ctx) return;
        canvas.width = Math.max(1, Math.floor(drawVp.width));
        canvas.height = Math.max(1, Math.floor(drawVp.height));
        canvas.style.width = `${cssVp.width}px`;
        canvas.style.height = `${cssVp.height}px`;

        renderTask = page.render({ canvas, canvasContext: ctx, viewport: drawVp });
        await renderTask.promise;
      } catch {
        // Ignore cancelled renders during fast resize/zoom.
      }
    };
    void render();
    return () => {
      cancelled = true;
      try { renderTask?.cancel?.(); } catch { /* ignore */ }
    };
  }, [doc, pageNumber, containerWidth, zoomFactor, inView]);

  return (
    <div
      ref={wrapRef}
      style={{ minHeight: `${dims.h}px` }}
      className="flex justify-center w-full"
    >
      <canvas
        ref={canvasRef}
        className={`rounded-md shadow-lg bg-white max-w-none ${invert ? 'invert hue-rotate-180' : ''}`}
      />
    </div>
  );
}
