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
    const startScrollLeft = container?.scrollLeft ?? 0;
    const startScrollTop = container?.scrollTop ?? 0;
    const startContentX = e.clientX + startScrollLeft;
    const startContentY = e.clientY + startScrollTop;
    const prevUserSelect = document.body.style.userSelect;
    const visitedBoxes = new Map<string, { left: number; top: number; right: number; bottom: number }>();
    let moved = false;
    let rafId: number | null = null;
    let scrollRafId: number | null = null;
    let lastClientX = e.clientX;
    let lastClientY = e.clientY;
    let prevHitKey = baseIds.join('\0');

    const flushMove = () => {
      rafId = null;
      const curScrollLeft = container?.scrollLeft ?? 0;
      const curScrollTop = container?.scrollTop ?? 0;
      const startX = startContentX - curScrollLeft;
      const startY = startContentY - curScrollTop;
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

      const cLeft = left + curScrollLeft;
      const cTop = top + curScrollTop;
      const cRight = cLeft + width;
      const cBottom = cTop + height;
      const tol = 2;
      const scope = container ?? document;
      scope.querySelectorAll<HTMLElement>('[data-file-card="true"][data-node-id]').forEach((el) => {
        const id = el.getAttribute('data-node-id');
        if (!id) return;
        const b = el.getBoundingClientRect();
        visitedBoxes.set(id, {
          left: b.left + curScrollLeft,
          top: b.top + curScrollTop,
          right: b.right + curScrollLeft,
          bottom: b.bottom + curScrollTop,
        });
      });
      const hit = new Set<string>(baseIds);
      for (const [id, b] of visitedBoxes) {
        if (b.left - tol < cRight && b.right + tol > cLeft && b.top - tol < cBottom && b.bottom + tol > cTop) {
          hit.add(id);
        }
      }
      const nextIds = Array.from(hit);
      const nextKey = nextIds.join('\0');
      if (nextKey !== prevHitKey) {
        prevHitKey = nextKey;
        onSelectIds(nextIds);
      }
    };

    const tickEdgeScroll = () => {
      scrollRafId = null;
      if (!container || !moved) return;
      const cRect = container.getBoundingClientRect();
      const edge = 40;
      let deltaY = 0;
      if (lastClientY < cRect.top + edge) deltaY = -Math.max(4, Math.round((cRect.top + edge - lastClientY) * 0.4));
      else if (lastClientY > cRect.bottom - edge) deltaY = Math.max(4, Math.round((lastClientY - (cRect.bottom - edge)) * 0.4));
      if (deltaY !== 0) {
        const prev = container.scrollTop;
        container.scrollTop += deltaY;
        if (container.scrollTop !== prev) {
          flushMove();
          scrollRafId = window.requestAnimationFrame(tickEdgeScroll);
        }
      }
    };

    const onMove = (ev: MouseEvent) => {
      lastClientX = ev.clientX;
      lastClientY = ev.clientY;
      if (rafId === null) {
        rafId = window.requestAnimationFrame(flushMove);
      }
      if (container && scrollRafId === null) {
        scrollRafId = window.requestAnimationFrame(tickEdgeScroll);
      }
    };

    const cleanupDrag = () => {
      if (rafId !== null) {
        window.cancelAnimationFrame(rafId);
        rafId = null;
      }
      if (scrollRafId !== null) {
        window.cancelAnimationFrame(scrollRafId);
        scrollRafId = null;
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
