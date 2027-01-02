import { useCallback, useEffect, useRef, useState } from 'react';

interface UsePhotoGesturesOpts {
  rotation?: number;
  onPrev?: () => void;
  onNext?: () => void;
  onClose?: () => void;
  onToggleHud?: () => void;
}

function unrotateDelta(dx: number, dy: number, rotationDeg: number): { dx: number; dy: number } {
  const rad = ((-rotationDeg % 360) * Math.PI) / 180;
  const c = Math.cos(rad);
  const s = Math.sin(rad);
  return { dx: dx * c - dy * s, dy: dx * s + dy * c };
}

export function usePhotoGestures({ rotation = 0, onPrev, onNext, onClose, onToggleHud }: UsePhotoGesturesOpts) {
  const [zoom, setZoom] = useState(1);
  const [offset, setOffset] = useState({ x: 0, y: 0 });
  const [dismissY, setDismissY] = useState(0);
  const [swipeX, setSwipeX] = useState(0);
  const [dragging, setDragging] = useState(false);

  const startRef = useRef<{
    x: number;
    y: number;
    ox: number;
    oy: number;
    dist: number;
    z: number;
    moved: boolean;
    wasPinch: boolean;
  } | null>(null);
  const dragRef = useRef<{ x: number; y: number; ox: number; oy: number } | null>(null);
  const lastTapRef = useRef(0);
  const singleTapTimerRef = useRef<number | null>(null);
  const lastPinchEndRef = useRef(0);

  useEffect(() => {
    return () => {
      if (singleTapTimerRef.current !== null) window.clearTimeout(singleTapTimerRef.current);
    };
  }, []);

  const reset = useCallback(() => {
    setZoom(1);
    setOffset({ x: 0, y: 0 });
    setDismissY(0);
    setSwipeX(0);
    setDragging(false);
    dragRef.current = null;
  }, []);

  const toggleZoom = useCallback(() => {
    setZoom((z) => {
      if (z > 1.05) {
        setOffset({ x: 0, y: 0 });
        return 1;
      }
      return 2.5;
    });
  }, []);

  const setZoomClamped = useCallback((next: number) => {
    const clamped = Math.min(4, Math.max(1, +next.toFixed(2)));
    setZoom(clamped);
    if (clamped <= 1.01) setOffset({ x: 0, y: 0 });
  }, []);

  const zoomIn = useCallback(() => {
    setZoom((z) => Math.min(4, Math.round((z + 0.5) * 100) / 100));
  }, []);

  const zoomOut = useCallback(() => {
    setZoom((z) => {
      const next = Math.max(1, Math.round((z - 0.5) * 100) / 100);
      if (next <= 1.01) setOffset({ x: 0, y: 0 });
      return next;
    });
  }, []);

  const onTouchStart = (e: React.TouchEvent) => {
    if (e.touches.length === 2) {
      if (singleTapTimerRef.current !== null) {
        window.clearTimeout(singleTapTimerRef.current);
        singleTapTimerRef.current = null;
      }
      const dx = e.touches[0].clientX - e.touches[1].clientX;
      const dy = e.touches[0].clientY - e.touches[1].clientY;
      startRef.current = {
        x: 0, y: 0, ox: offset.x, oy: offset.y,
        dist: Math.hypot(dx, dy), z: zoom, moved: true, wasPinch: true,
      };
      setDragging(true);
      return;
    }
    if (e.touches.length === 1) {
      const t = e.touches[0];
      startRef.current = {
        x: t.clientX, y: t.clientY, ox: offset.x, oy: offset.y,
        dist: 0, z: zoom, moved: false, wasPinch: false,
      };
      setDragging(true);
    }
  };

  const onTouchMove = (e: React.TouchEvent) => {
    const s = startRef.current;
    if (!s) return;
    if (e.touches.length === 2 && s.dist > 0) {
      s.wasPinch = true;
      const dx = e.touches[0].clientX - e.touches[1].clientX;
      const dy = e.touches[0].clientY - e.touches[1].clientY;
      const next = Math.min(4, Math.max(1, s.z * (Math.hypot(dx, dy) / s.dist)));
      setZoom(next);
      if (next <= 1.02) setOffset({ x: 0, y: 0 });
      return;
    }
    if (e.touches.length === 1 && !s.wasPinch) {
      const dx = e.touches[0].clientX - s.x;
      const dy = e.touches[0].clientY - s.y;
      if (Math.hypot(dx, dy) > 16) s.moved = true;
      if (zoom > 1.02) {
        const p = unrotateDelta(dx, dy, rotation);
        setOffset({ x: s.ox + p.dx, y: s.oy + p.dy });
      } else if (Math.abs(dy) > Math.abs(dx) && dy > 10 && Date.now() - lastPinchEndRef.current > 300) {
        setDismissY(dy);
        setSwipeX(0);
      } else if (Math.abs(dx) > Math.abs(dy)) {
        setSwipeX(dx);
        setDismissY(0);
      }
    }
  };

  const onTouchEnd = (e: React.TouchEvent) => {
    const s = startRef.current;
    setDragging(false);
    if (!s) return;
    if (s.wasPinch) {
      lastPinchEndRef.current = Date.now();
      if (e.touches.length === 0) {
        startRef.current = null;
      }
      setDismissY(0);
      setSwipeX(0);
      return;
    }
    startRef.current = null;

    if (!s.moved && e.changedTouches.length === 1) {
      const now = Date.now();
      if (now - lastTapRef.current < 280) {
        if (singleTapTimerRef.current !== null) {
          window.clearTimeout(singleTapTimerRef.current);
          singleTapTimerRef.current = null;
        }
        lastTapRef.current = 0;
        e.preventDefault();
        toggleZoom();
      } else {
        lastTapRef.current = now;
        if (singleTapTimerRef.current !== null) window.clearTimeout(singleTapTimerRef.current);
        singleTapTimerRef.current = window.setTimeout(() => {
          singleTapTimerRef.current = null;
          onToggleHud?.();
        }, 250);
      }
      setDismissY(0);
      setSwipeX(0);
      return;
    }

    const pinchCooldown = Date.now() - lastPinchEndRef.current < 300;
    if (zoom <= 1.02 && !pinchCooldown && e.changedTouches.length === 1) {
      const dx = e.changedTouches[0].clientX - s.x;
      const dy = e.changedTouches[0].clientY - s.y;
      if (dy > 95 && Math.abs(dy) > Math.abs(dx)) {
        setDismissY(0);
        setSwipeX(0);
        onClose?.();
        return;
      }
      if (dx > 60 && Math.abs(dx) > Math.abs(dy)) onPrev?.();
      else if (dx < -60 && Math.abs(dx) > Math.abs(dy)) onNext?.();
    }
    setDismissY(0);
    setSwipeX(0);
  };

  const onWheel = (e: React.WheelEvent) => {
    if (e.deltaY === 0) return;
    const delta = e.deltaY < 0 ? 0.25 : -0.25;
    setZoomClamped(zoom + delta);
  };

  const onMouseDown = (e: React.MouseEvent) => {
    if (zoom <= 1.02 || e.button !== 0) return;
    dragRef.current = { x: e.clientX, y: e.clientY, ox: offset.x, oy: offset.y };
    setDragging(true);
  };

  const onMouseMove = (e: React.MouseEvent) => {
    const d = dragRef.current;
    if (!d) return;
    const p = unrotateDelta(e.clientX - d.x, e.clientY - d.y, rotation);
    setOffset({ x: d.ox + p.dx, y: d.oy + p.dy });
  };

  const onMouseUp = () => {
    dragRef.current = null;
    setDragging(false);
  };

  const transformStyle: React.CSSProperties = {
    transform: `translate3d(${offset.x + swipeX}px, ${offset.y + dismissY}px, 0) scale(${zoom})`,
    transition: dragging ? 'none' : 'transform 200ms cubic-bezier(0.23, 1, 0.32, 1)',
    willChange: 'transform',
  };

  return {
    zoom,
    dismissY,
    swipeX,
    backdropOpacity: dismissY > 0 ? Math.max(0.2, 1 - dismissY / 320) : 1,
    transformStyle,
    reset,
    toggleZoom,
    fitZoom: () => setZoomClamped(1),
    zoom200: () => setZoomClamped(2),
    zoomIn,
    zoomOut,
    handlers: {
      onTouchStart,
      onTouchMove,
      onTouchEnd,
      onDoubleClick: toggleZoom,
      onWheel,
      onMouseDown,
      onMouseMove,
      onMouseUp,
      onMouseLeave: onMouseUp,
    },
  };
}
