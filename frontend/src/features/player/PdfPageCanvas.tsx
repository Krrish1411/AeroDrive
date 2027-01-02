import { useEffect, useRef, useState } from 'react';
import { formatUserError } from '../../lib/formatUserError';
import type { PDFDocumentProxy } from 'pdfjs-dist';

interface PdfPageCanvasProps {
  doc: PDFDocumentProxy;
  pageNumber: number;
  containerWidth: number;
  zoomFactor: number;
  invert: boolean;
  isPinching?: boolean;
  registerObserver: (el: Element, cb: (ent: IntersectionObserverEntry) => void) => () => void;
  onVisible?: (pageNumber: number) => void;
}

export function PdfPageCanvas({
  doc,
  pageNumber,
  containerWidth,
  zoomFactor,
  invert,
  isPinching = false,
  registerObserver,
  onVisible,
}: PdfPageCanvasProps) {
  const wrapRef = useRef<HTMLDivElement | null>(null);
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const textLayerRef = useRef<HTMLDivElement | null>(null);
  const [inView, setInView] = useState(pageNumber <= 2);
  const [baseSize, setBaseSize] = useState<{ w: number; h: number } | null>(null);
  const [pageError, setPageError] = useState<string | null>(null);
  const [retryKey, setRetryKey] = useState(0);

  const avail = Math.max(240, containerWidth - 24);
  const fitScale = baseSize ? Math.min(2.5, Math.max(0.35, avail / baseSize.w)) : 1;
  const cssScale = fitScale * zoomFactor;
  const dims = baseSize
    ? { w: Math.round(baseSize.w * cssScale), h: Math.round(baseSize.h * cssScale) }
    : { w: Math.round(avail * zoomFactor), h: Math.round(420 * zoomFactor) };

  useEffect(() => {
    const el = wrapRef.current;
    if (!el) return;
    return registerObserver(el, (ent) => {
      setInView(ent.isIntersecting);
      if (ent.isIntersecting && ent.intersectionRatio >= 0.35) {
        onVisible?.(pageNumber);
      }
    });
  }, [pageNumber, registerObserver, onVisible]);

  useEffect(() => {
    if (!inView || containerWidth <= 0) {
      const c = canvasRef.current;
      if (c && (c.width > 0 || c.height > 0)) { c.width = 0; c.height = 0; }
      if (textLayerRef.current && textLayerRef.current.innerHTML !== '') textLayerRef.current.innerHTML = '';
      return;
    }
    let cancelled = false;
    let renderTask: { cancel?: () => void; promise: Promise<void> } | null = null;
    const effectCanvas = canvasRef.current;
    const effectTextLayer = textLayerRef.current;

    const render = async () => {
      try {
        const page = await doc.getPage(pageNumber);
        if (cancelled) return;
        const base = page.getViewport({ scale: 1 });
        setBaseSize((prev) =>
          prev && prev.w === base.width && prev.h === base.height
            ? prev
            : { w: base.width, h: base.height }
        );
        const avail = Math.max(240, containerWidth - 24);
        const fitScale = Math.min(2.5, Math.max(0.35, avail / base.width));
        const cssScale = fitScale * zoomFactor;
        const dpr = Math.min(window.devicePixelRatio || 1, 2.5);

        const cssVp = page.getViewport({ scale: cssScale });
        const drawVp = page.getViewport({ scale: cssScale * dpr });
        setPageError(null);

        const canvas = canvasRef.current;
        if (!canvas || cancelled) return;
        const offscreen = document.createElement('canvas');
        try {
          offscreen.width = Math.max(1, Math.floor(drawVp.width));
          offscreen.height = Math.max(1, Math.floor(drawVp.height));
          const offCtx = offscreen.getContext('2d');
          if (!offCtx) return;

          renderTask = page.render({ canvas: offscreen, canvasContext: offCtx, viewport: drawVp, intent: 'display' });
          await renderTask.promise;
          if (cancelled || !canvasRef.current) return;
          const liveCanvas = canvasRef.current;
          const liveCtx = liveCanvas.getContext('2d');
          if (liveCtx) {
            liveCanvas.width = offscreen.width;
            liveCanvas.height = offscreen.height;
            liveCtx.drawImage(offscreen, 0, 0);
          }
        } finally {
          offscreen.width = 0;
          offscreen.height = 0;
        }
        if (!cancelled && textLayerRef.current) {
          const pdfjs = await import('pdfjs-dist');
          const tc = await page.getTextContent();
          if (cancelled || !textLayerRef.current) return;
          const layer = textLayerRef.current;
          layer.innerHTML = '';
          const frag = document.createDocumentFragment();
          for (const raw of tc.items) {
            const it = raw as { str?: string; transform?: number[]; height?: number };
            if (!it.str || !it.transform) continue;
            const tx = pdfjs.Util.transform(cssVp.transform, it.transform);
            const span = document.createElement('span');
            span.textContent = it.str;
            const fs = Math.max(6, Math.hypot(tx[2], tx[3]) || (it.height ?? 10) * cssScale);
            span.style.cssText = `position:absolute;left:${tx[4]}px;top:${tx[5] - fs}px;font-size:${fs}px;white-space:pre;transform-origin:0 0;`;
            frag.appendChild(span);
          }
          layer.appendChild(frag);
        }
      } catch (err) {
        const name = (err as { name?: string } | null)?.name;
        if (!cancelled && name !== 'RenderingCancelledException') {
          setPageError(formatUserError(err, 'Unable to render page'));
        }
      }
    };
    void render();
    return () => {
      cancelled = true;
      try { renderTask?.cancel?.(); } catch { /* ignore */ }
      if (effectCanvas && (effectCanvas.width > 0 || effectCanvas.height > 0)) { effectCanvas.width = 0; effectCanvas.height = 0; }
      if (effectTextLayer && effectTextLayer.innerHTML !== '') effectTextLayer.innerHTML = '';
    };
  }, [doc, pageNumber, containerWidth, zoomFactor, inView, retryKey]);

  return (
    <div
      ref={wrapRef}
      style={{ minHeight: `${dims.h}px` }}
      className="w-fit min-w-full"
    >
      {pageError ? (
        <div role="alert" className="flex flex-col items-center justify-center gap-2 rounded-md border border-[var(--border-subtle)] bg-surface px-4 py-8 text-xs text-danger">
          <span>Page {pageNumber} failed to render</span>
          <button
            type="button"
            onClick={() => setRetryKey((k) => k + 1)}
            className="min-h-[44px] sm:min-h-[32px] px-3 rounded-lg bg-drive text-canvas font-semibold"
          >
            Retry page
          </button>
        </div>
      ) : (
        <div className="relative mx-auto" style={{ width: `${dims.w}px`, height: `${dims.h}px` }}>
          <canvas
            ref={canvasRef}
            role="img"
            aria-label={`PDF page ${pageNumber}`}
            style={{ width: '100%', height: '100%' }}
            className={`rounded-md shadow-lg bg-white max-w-none block ${invert ? 'invert hue-rotate-180' : ''}`}
          />
          <div
            ref={textLayerRef}
            className={`absolute inset-0 overflow-hidden select-text text-transparent leading-none ${isPinching ? 'pointer-events-none' : 'pointer-events-auto'}`}
          />
        </div>
      )}
    </div>
  );
}
