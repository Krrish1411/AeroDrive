import { useEffect, useLayoutEffect, useRef, useState, type RefObject } from 'react';
import {
  clampPdfZoom,
  computePinchAnchor,
  measureTouchDistance,
  type PinchAnchor,
  type PinchOrigin,
} from './pdfPinchMath';

interface UsePdfPinchZoomResult {
  zoomFactor: number;
  setZoomFactor: React.Dispatch<React.SetStateAction<number>>;
  isPinching: boolean;
  pinchStyle: React.CSSProperties | undefined;
}

export function usePdfPinchZoom(
  scrollRef: RefObject<HTMLDivElement | null>,
  readyKey: unknown
): UsePdfPinchZoomResult {
  const [zoomFactor, setZoomFactor] = useState(1);
  const [previewScale, setPreviewScale] = useState(1);
  const [previewDelta, setPreviewDelta] = useState<{ dx: number; dy: number }>({ dx: 0, dy: 0 });
  const [pinchOrigin, setPinchOrigin] = useState<PinchOrigin>({ x: 0, y: 0 });
  const [isPinching, setIsPinching] = useState(false);

  const zoomRef = useRef(1);
  const previewScaleRef = useRef(1);
  const previewDeltaRef = useRef<{ dx: number; dy: number }>({ dx: 0, dy: 0 });
  const justPinchedRef = useRef(false);
  const startDistRef = useRef<number | null>(null);
  const startZoomRef = useRef(1);
  const startMidRef = useRef<{ x: number; y: number } | null>(null);
  const anchorRef = useRef<PinchAnchor | null>(null);
  const pendingScrollRef = useRef<PinchAnchor | null>(null);
  const lastTapRef = useRef<{ t: number; x: number; y: number } | null>(null);
  zoomRef.current = zoomFactor;

  useLayoutEffect(() => {
    const a = pendingScrollRef.current;
    const el = scrollRef.current;
    if (!el) return;
    if (!a && zoomFactor > 1.01) return;
    pendingScrollRef.current = null;
    const applyScroll = () => {
      if (zoomFactor <= 1.01) {
        el.scrollLeft = 0;
      } else if (a) {
        const maxLeft = Math.max(0, el.scrollWidth - el.clientWidth);
        el.scrollLeft = Math.min(maxLeft, Math.max(0, a.rx * el.scrollWidth - a.midX));
      }
      if (a) {
        const maxTop = Math.max(0, el.scrollHeight - el.clientHeight);
        el.scrollTop = Math.min(maxTop, Math.max(0, a.ry * el.scrollHeight - a.midY));
      }
    };
    const prevW = el.scrollWidth;
    const prevH = el.scrollHeight;
    applyScroll();
    const raf = window.requestAnimationFrame(() => {
      if (el.scrollWidth !== prevW || el.scrollHeight !== prevH) {
        applyScroll();
      }
    });
    return () => window.cancelAnimationFrame(raf);
  }, [zoomFactor, scrollRef]);

  useEffect(() => {
    const el = scrollRef.current;
    if (!el) return;

    const commitPinch = () => {
      if (!startDistRef.current) return;
      const committed = clampPdfZoom(+(startZoomRef.current * previewScaleRef.current).toFixed(2));
      const baseAnchor = anchorRef.current;
      const finalDelta = previewDeltaRef.current;
      startDistRef.current = null;
      startMidRef.current = null;
      previewScaleRef.current = 1;
      previewDeltaRef.current = { dx: 0, dy: 0 };
      pendingScrollRef.current = baseAnchor
        ? {
            rx: baseAnchor.rx,
            ry: baseAnchor.ry,
            midX: baseAnchor.midX + finalDelta.dx,
            midY: baseAnchor.midY + finalDelta.dy,
          }
        : null;
      anchorRef.current = null;
      setPreviewScale(1);
      setPreviewDelta({ dx: 0, dy: 0 });
      setIsPinching(false);
      setZoomFactor(committed);
    };

    const onTouchStart = (e: TouchEvent) => {
      if (e.touches.length === 2) {
        justPinchedRef.current = true;
        startDistRef.current = measureTouchDistance(e.touches as unknown as React.TouchList);
        startZoomRef.current = zoomRef.current;
        const rect = el.getBoundingClientRect();
        startMidRef.current = {
          x: (e.touches[0].clientX + e.touches[1].clientX) / 2 - rect.left,
          y: (e.touches[0].clientY + e.touches[1].clientY) / 2 - rect.top,
        };
        const { anchor, origin } = computePinchAnchor(e.touches as unknown as React.TouchList, el);
        anchorRef.current = anchor;
        setPinchOrigin(origin);
        setIsPinching(true);
        return;
      }
      if (e.touches.length === 1 && !justPinchedRef.current) {
        const now = Date.now();
        const t = e.touches[0];
        const prev = lastTapRef.current;
        if (prev && now - prev.t < 280 && Math.hypot(t.clientX - prev.x, t.clientY - prev.y) < 28) {
          lastTapRef.current = null;
          const rect = el.getBoundingClientRect();
          const midX = t.clientX - rect.left;
          const midY = t.clientY - rect.top;
          pendingScrollRef.current = {
            rx: (el.scrollLeft + midX) / Math.max(1, el.scrollWidth),
            ry: (el.scrollTop + midY) / Math.max(1, el.scrollHeight),
            midX,
            midY,
          };
          setZoomFactor(zoomRef.current > 1.15 ? 1 : 2);
        } else {
          lastTapRef.current = { t: now, x: t.clientX, y: t.clientY };
        }
      }
    };

    const onTouchMove = (e: TouchEvent) => {
      if (e.touches.length === 2 && startDistRef.current) {
        e.preventDefault();
        const dist = measureTouchDistance(e.touches as unknown as React.TouchList);
        if (dist < 16 || startDistRef.current < 16) return;
        const ratio = dist / startDistRef.current;
        const nextScale = clampPdfZoom(startZoomRef.current * ratio) / startZoomRef.current;
        previewScaleRef.current = nextScale;
        setPreviewScale(nextScale);
        if (startMidRef.current) {
          const rect = el.getBoundingClientRect();
          const midX = (e.touches[0].clientX + e.touches[1].clientX) / 2 - rect.left;
          const midY = (e.touches[0].clientY + e.touches[1].clientY) / 2 - rect.top;
          const nextDelta = { dx: midX - startMidRef.current.x, dy: midY - startMidRef.current.y };
          previewDeltaRef.current = nextDelta;
          setPreviewDelta(nextDelta);
        }
      } else if (justPinchedRef.current && e.touches.length === 1) {
        e.preventDefault();
      }
    };

    const onTouchEnd = (e: TouchEvent) => {
      if (startDistRef.current && e.touches.length < 2) commitPinch();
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
  }, [scrollRef, readyKey]);

  const pinchStyle =
    isPinching || previewScale !== 1
      ? {
          transform: `translate3d(${previewDelta.dx}px, ${previewDelta.dy}px, 0) scale(${previewScale})`,
          transformOrigin: `${pinchOrigin.x}px ${pinchOrigin.y}px`,
          willChange: 'transform',
        }
      : undefined;

  return { zoomFactor, setZoomFactor, isPinching, pinchStyle };
}
