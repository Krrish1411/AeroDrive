import { useCallback, useEffect, useRef, useState, type RefObject } from 'react';

interface TouchDragState {
  active: boolean;
  ids: string[];
  label: string;
  hoveredFolderId: string | null;
}

const IDLE_DRAG: TouchDragState = {
  active: false,
  ids: [],
  label: '',
  hoveredFolderId: null,
};

const EDGE_ZONE_PX = 84;
const MIN_SCROLL_PX = 3;
const MAX_SCROLL_PX = 26;

export function useTouchDrag(
  onDropToFolder: (targetFolderId: string, ids: string[]) => void,
  scrollRef?: RefObject<HTMLElement | null>
) {
  const [drag, setDrag] = useState<TouchDragState>(IDLE_DRAG);
  const ghostRef = useRef<HTMLDivElement | null>(null);
  const timerRef = useRef<number | null>(null);
  const rafRef = useRef<number | null>(null);
  const activeRef = useRef(false);
  const idsRef = useRef<string[]>([]);
  const hoveredRef = useRef<string | null>(null);
  const pointerRef = useRef<{ x: number; y: number }>({ x: 0, y: 0 });
  const startPosRef = useRef<{ x: number; y: number } | null>(null);
  const edgeHoldStartRef = useRef<number | null>(null);

  const stopAutoScroll = useCallback(() => {
    if (rafRef.current !== null) {
      window.cancelAnimationFrame(rafRef.current);
      rafRef.current = null;
    }
  }, []);

  const hitTestFolder = useCallback((x: number, y: number): string | null => {
    const el = document.elementFromPoint(x, y) as HTMLElement | null;
    const folderEl = el?.closest('[data-drop-folder-id]') as HTMLElement | null;
    const fid = folderEl?.getAttribute('data-drop-folder-id') ?? null;
    return fid && !idsRef.current.includes(fid) ? fid : null;
  }, []);

  const applyGhostTransform = useCallback((x: number, y: number) => {
    const el = ghostRef.current;
    if (!el || typeof window === 'undefined') return;
    const clampedX = Math.max(12, Math.min(x - 40, window.innerWidth - 180));
    const clampedY = Math.max(48, Math.min(y - 56, window.innerHeight - 64));
    el.style.transform = `translate3d(${Math.round(clampedX)}px, ${Math.round(clampedY)}px, 0)`;
  }, []);

  const cancel = useCallback(() => {
    if (timerRef.current !== null) {
      window.clearTimeout(timerRef.current);
      timerRef.current = null;
    }
    stopAutoScroll();
    activeRef.current = false;
    hoveredRef.current = null;
    startPosRef.current = null;
    edgeHoldStartRef.current = null;
    setDrag((prev) => (prev.active || prev.hoveredFolderId !== null ? IDLE_DRAG : prev));
  }, [stopAutoScroll]);

  const startPending = useCallback((x: number, y: number, ids: string[], label: string) => {
    if (activeRef.current) cancel();
    if (timerRef.current !== null) window.clearTimeout(timerRef.current);
    idsRef.current = ids;
    pointerRef.current = { x, y };
    startPosRef.current = { x, y };
    timerRef.current = window.setTimeout(() => {
      timerRef.current = null;
      activeRef.current = true;
      try { navigator.vibrate?.(15); } catch { /* ignore */ }
      setDrag({ active: true, ids, label, hoveredFolderId: null });
      window.requestAnimationFrame(() => applyGhostTransform(pointerRef.current.x, pointerRef.current.y));
    }, 260);
  }, [applyGhostTransform, cancel]);

  const move = useCallback((x: number, y: number) => {
    pointerRef.current = { x, y };
    if (!activeRef.current && startPosRef.current) {
      if (Math.hypot(x - startPosRef.current.x, y - startPosRef.current.y) > 8) {
        cancel();
        return;
      }
    }
    if (!activeRef.current) return;
    applyGhostTransform(x, y);
    const validFid = hitTestFolder(x, y);
    if (validFid !== hoveredRef.current) {
      hoveredRef.current = validFid;
      setDrag((prev) => (prev.hoveredFolderId === validFid ? prev : { ...prev, hoveredFolderId: validFid }));
    }
  }, [applyGhostTransform, cancel, hitTestFolder]);

  const end = useCallback(() => {
    if (timerRef.current !== null) {
      window.clearTimeout(timerRef.current);
      timerRef.current = null;
    }
    stopAutoScroll();
    if (activeRef.current && hoveredRef.current && idsRef.current.length > 0) {
      try { navigator.vibrate?.(15); } catch { /* ignore */ }
      onDropToFolder(hoveredRef.current, idsRef.current);
    }
    cancel();
  }, [cancel, onDropToFolder, stopAutoScroll]);

  useEffect(() => {
    return () => {
      cancel();
    };
  }, [cancel]);

  useEffect(() => {
    if (!drag.active) {
      stopAutoScroll();
      return;
    }
    const tick = () => {
      const container = scrollRef?.current;
      if (container && activeRef.current) {
        const rect = container.getBoundingClientRect();
        const py = pointerRef.current.y;
        let dir = 0;
        let ratio = 0;
        if (py < rect.top + EDGE_ZONE_PX) {
          dir = -1;
          ratio = Math.min(1, Math.max(0, (rect.top + EDGE_ZONE_PX - py) / EDGE_ZONE_PX));
        } else if (py > rect.bottom - EDGE_ZONE_PX) {
          dir = 1;
          ratio = Math.min(1, Math.max(0, (py - (rect.bottom - EDGE_ZONE_PX)) / EDGE_ZONE_PX));
        }
        let delta = 0;
        if (dir !== 0) {
          if (edgeHoldStartRef.current === null) edgeHoldStartRef.current = performance.now();
          const boost = Math.min(2.2, 1 + (performance.now() - edgeHoldStartRef.current) / 900);
          delta = Math.sign(dir) * Math.max(MIN_SCROLL_PX, Math.round(ratio * ratio * MAX_SCROLL_PX * boost));
        } else {
          edgeHoldStartRef.current = null;
        }
        if (delta !== 0) {
          const prev = container.scrollTop;
          container.scrollTop += delta;
          if (container.scrollTop !== prev) {
            const validFid = hitTestFolder(pointerRef.current.x, pointerRef.current.y);
            if (validFid !== hoveredRef.current) {
              hoveredRef.current = validFid;
              setDrag((s) => ({ ...s, hoveredFolderId: validFid }));
            }
          }
        }
      }
      rafRef.current = window.requestAnimationFrame(tick);
    };
    rafRef.current = window.requestAnimationFrame(tick);

    const onTouchMove = (e: TouchEvent) => {
      if (e.touches.length === 1) {
        e.preventDefault();
        move(e.touches[0].clientX, e.touches[0].clientY);
      }
    };
    const onTouchEnd = () => end();
    const onCancel = () => cancel();
    const onVisibility = () => {
      if (document.hidden) cancel();
    };
    window.addEventListener('touchmove', onTouchMove, { passive: false });
    window.addEventListener('touchend', onTouchEnd, { passive: true });
    window.addEventListener('touchcancel', onCancel, { passive: true });
    window.addEventListener('blur', onCancel);
    document.addEventListener('visibilitychange', onVisibility);
    return () => {
      stopAutoScroll();
      window.removeEventListener('touchmove', onTouchMove);
      window.removeEventListener('touchend', onTouchEnd);
      window.removeEventListener('touchcancel', onCancel);
      window.removeEventListener('blur', onCancel);
      document.removeEventListener('visibilitychange', onVisibility);
    };
  }, [cancel, drag.active, end, hitTestFolder, move, scrollRef, stopAutoScroll]);

  return { drag, ghostRef, startPending, move, end, cancel };
}
