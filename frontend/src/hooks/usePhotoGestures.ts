import { useCallback, useRef, useState } from 'react';

interface UsePhotoGesturesOpts {
  onPrev?: () => void;
  onNext?: () => void;
  onClose?: () => void;
  onToggleHud?: () => void;
}

export function usePhotoGestures({ onPrev, onNext, onClose, onToggleHud }: UsePhotoGesturesOpts) {
  const [zoom, setZoom] = useState(1);
  const [offset, setOffset] = useState({ x: 0, y: 0 });
  const [dismissY, setDismissY] = useState(0);
  const startRef = useRef<{ x: number; y: number; ox: number; oy: number; dist: number; z: number; moved: boolean } | null>(null);
  const lastTapRef = useRef(0);

  const reset = useCallback(() => {
    setZoom(1);
    setOffset({ x: 0, y: 0 });
    setDismissY(0);
  }, []);

  const toggleZoom = useCallback(() => {
    setZoom((z) => {
      if (z > 1) {
        setOffset({ x: 0, y: 0 });
        return 1;
      }
      return 2.5;
    });
  }, []);

  const onTouchStart = (e: React.TouchEvent) => {
    if (e.touches.length === 2) {
      const dx = e.touches[0].clientX - e.touches[1].clientX;
      const dy = e.touches[0].clientY - e.touches[1].clientY;
      startRef.current = { x: 0, y: 0, ox: offset.x, oy: offset.y, dist: Math.hypot(dx, dy), z: zoom, moved: true };
      return;
    }
    if (e.touches.length === 1) {
      const t = e.touches[0];
      startRef.current = { x: t.clientX, y: t.clientY, ox: offset.x, oy: offset.y, dist: 0, z: zoom, moved: false };
    }
  };

  const onTouchMove = (e: React.TouchEvent) => {
    const s = startRef.current;
    if (!s) return;
    if (e.touches.length === 2 && s.dist > 0) {
      const dx = e.touches[0].clientX - e.touches[1].clientX;
      const dy = e.touches[0].clientY - e.touches[1].clientY;
      const next = Math.min(4, Math.max(1, s.z * (Math.hypot(dx, dy) / s.dist)));
      setZoom(next);
      if (next <= 1.02) setOffset({ x: 0, y: 0 });
      return;
    }
    if (e.touches.length === 1) {
      const dx = e.touches[0].clientX - s.x;
      const dy = e.touches[0].clientY - s.y;
      if (Math.hypot(dx, dy) > 8) s.moved = true;
      if (zoom > 1) {
        setOffset({ x: s.ox + dx, y: s.oy + dy });
      } else if (dy > 12 && Math.abs(dy) > Math.abs(dx)) {
        setDismissY(dy);
      }
    }
  };

  const onTouchEnd = (e: React.TouchEvent) => {
    const s = startRef.current;
    startRef.current = null;
    if (!s) return;
    if (!s.moved && e.changedTouches.length === 1) {
      const now = Date.now();
      if (now - lastTapRef.current < 280) {
        toggleZoom();
        lastTapRef.current = 0;
      } else {
        lastTapRef.current = now;
        if (zoom === 1) onToggleHud?.();
      }
      setDismissY(0);
      return;
    }
    if (zoom === 1 && e.changedTouches.length === 1) {
      const dx = e.changedTouches[0].clientX - s.x;
      const dy = e.changedTouches[0].clientY - s.y;
      if (dy > 90 && Math.abs(dy) > Math.abs(dx)) {
        setDismissY(0);
        onClose?.();
        return;
      }
      if (dx > 60 && Math.abs(dx) > Math.abs(dy)) onPrev?.();
      else if (dx < -60 && Math.abs(dx) > Math.abs(dy)) onNext?.();
    }
    setDismissY(0);
  };

  const transformStyle: React.CSSProperties = {
    transform: `translate3d(${offset.x}px, ${offset.y + dismissY}px, 0) scale(${zoom})`,
    transition: startRef.current ? 'none' : 'transform 160ms cubic-bezier(0.22, 1, 0.36, 1)',
  };

  return {
    zoom,
    dismissY,
    backdropOpacity: dismissY > 0 ? Math.max(0.2, 1 - dismissY / 320) : 1,
    transformStyle,
    reset,
    toggleZoom,
    zoomIn: () => setZoom((z) => Math.min(4, +(z + 0.5).toFixed(2))),
    zoomOut: () => setZoom((z) => { const n = Math.max(1, +(z - 0.5).toFixed(2)); if (n === 1) setOffset({ x: 0, y: 0 }); return n; }),
    handlers: { onTouchStart, onTouchMove, onTouchEnd, onDoubleClick: toggleZoom },
  };
}
