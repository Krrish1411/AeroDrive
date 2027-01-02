import { useCallback, useEffect, useRef, useState, type MouseEvent as ReactMouseEvent, type RefObject } from 'react';

export interface MarqueeRect {
  left: number;
  top: number;
  width: number;
  height: number;
}

/**
 * Desktop mouse rubber-band marquee selection scoped to containerRef.
 * Supports Ctrl/Shift additive selection and 2px any-touch edge intersection.
 */
export function useMarqueeSelect(
  onSelectIds: (ids: string[]) => void,
  containerRef?: RefObject<HTMLElement | null>,
  getExistingIds?: () => string[],
) {
  const [rect, setRect] = useState<MarqueeRect | null>(null);
  const justDraggedRef = useRef(false);
  const clearJustDraggedTimerRef = useRef<number | null>(null);
  const activeCleanupRef = useRef<(() => void) | null>(null);

  useEffect(() => {
    return () => {
      activeCleanupRef.current?.();
      activeCleanupRef.current = null;
      if (clearJustDraggedTimerRef.current !== null) {
        window.clearTimeout(clearJustDraggedTimerRef.current);
        clearJustDraggedTimerRef.current = null;
      }
    };
  }, []);

  const consumeJustDragged = useCallback(() => {
    const val = justDraggedRef.current;
    justDraggedRef.current = false;
    if (clearJustDraggedTimerRef.current !== null) {
      window.clearTimeout(clearJustDraggedTimerRef.current);
      clearJustDraggedTimerRef.current = null;
    }
    return val;
  }, []);

  const onMouseDown = (e: ReactMouseEvent<HTMLElement>) => {
    if (e.button !== 0) return;
    const target = e.target as HTMLElement | null;
    if (!target) return;
    const container = containerRef?.current;
    if (container) {
      if (!container.contains(target)) return;
      const cRect = container.getBoundingClientRect();
      if (e.clientX >= cRect.right - 12) return;
    }
    if (target.closest('[data-file-card="true"], button, input, a, [role="menu"], [role="dialog"]')) return;

    const additive = e.ctrlKey || e.metaKey || e.shiftKey;
    const baseIds = additive ? (getExistingIds?.() ?? []) : [];
    const startX = e.clientX;
    const startY = e.clientY;
    const prevUserSelect = document.body.style.userSelect;
    let moved = false;
    let rafId: number | null = null;
    let lastClientX = startX;
    let lastClientY = startY;
    let prevHitKey = baseIds.join('\0');

    const flushMove = () => {
      rafId = null;
      const dx = lastClientX - startX;
      const dy = lastClientY - startY;
      if (!moved && Math.hypot(dx, dy) < 4) return;
      if (!moved) {
        moved = true;
        document.body.style.userSelect = 'none';
      }
      const left = Math.min(startX, lastClientX);
      const top = Math.min(startY, lastClientY);
      const width = Math.abs(dx);
      const height = Math.abs(dy);
      setRect({ left, top, width, height });

      const right = left + width;
      const bottom = top + height;
      const tol = 2;
      const hit = new Set<string>(baseIds);
      const scope = container ?? document;
      scope.querySelectorAll<HTMLElement>('[data-file-card="true"][data-node-id]').forEach((el) => {
        const b = el.getBoundingClientRect();
        if (b.left - tol < right && b.right + tol > left && b.top - tol < bottom && b.bottom + tol > top) {
          const id = el.getAttribute('data-node-id');
          if (id) hit.add(id);
        }
      });
      const nextIds = Array.from(hit);
      const nextKey = nextIds.join('\0');
      if (nextKey !== prevHitKey) {
        prevHitKey = nextKey;
        onSelectIds(nextIds);
      }
    };

    const onMove = (ev: MouseEvent) => {
      lastClientX = ev.clientX;
      lastClientY = ev.clientY;
      if (rafId === null) {
        rafId = window.requestAnimationFrame(flushMove);
      }
    };

    const cleanupDrag = () => {
      if (rafId !== null) {
        window.cancelAnimationFrame(rafId);
        rafId = null;
      }
      window.removeEventListener('mousemove', onMove);
      window.removeEventListener('mouseup', onUp);
      window.removeEventListener('blur', onCancel);
      window.removeEventListener('keydown', onKeyDown);
      if (activeCleanupRef.current === cleanupDrag) activeCleanupRef.current = null;
      if (moved) {
        document.body.style.userSelect = prevUserSelect;
      }
    };

    const onCancel = () => {
      cleanupDrag();
      setRect(null);
    };

    const onKeyDown = (ev: KeyboardEvent) => {
      if (ev.key === 'Escape') onCancel();
    };

    const onUp = () => {
      cleanupDrag();
      if (moved) {
        justDraggedRef.current = true;
        if (clearJustDraggedTimerRef.current !== null) window.clearTimeout(clearJustDraggedTimerRef.current);
        clearJustDraggedTimerRef.current = window.setTimeout(() => {
          justDraggedRef.current = false;
          clearJustDraggedTimerRef.current = null;
        }, 150);
      }
      setRect(null);
    };

    activeCleanupRef.current?.();
    activeCleanupRef.current = cleanupDrag;
    window.addEventListener('mousemove', onMove);
    window.addEventListener('mouseup', onUp);
    window.addEventListener('blur', onCancel);
    window.addEventListener('keydown', onKeyDown);
  };

  return { rect, onMouseDown, consumeJustDragged };
}
