import { useState, type MouseEvent as ReactMouseEvent } from 'react';

export interface MarqueeRect {
  left: number;
  top: number;
  width: number;
  height: number;
}

/**
 * Desktop mouse rubber-band marquee selection for [data-file-card="true"] items.
 */
export function useMarqueeSelect(onSelectIds: (ids: string[]) => void) {
  const [rect, setRect] = useState<MarqueeRect | null>(null);

  const onMouseDown = (e: ReactMouseEvent<HTMLElement>) => {
    if (e.button !== 0) return;
    if ((e.target as HTMLElement | null)?.closest('[data-file-card="true"], button, input, a')) return;

    const startX = e.clientX;
    const startY = e.clientY;
    let moved = false;

    const onMove = (ev: MouseEvent) => {
      const dx = ev.clientX - startX;
      const dy = ev.clientY - startY;
      if (!moved && Math.hypot(dx, dy) < 6) return;
      moved = true;

      const left = Math.min(startX, ev.clientX);
      const top = Math.min(startY, ev.clientY);
      const width = Math.abs(dx);
      const height = Math.abs(dy);
      setRect({ left, top, width, height });

      const right = left + width;
      const bottom = top + height;
      const hit: string[] = [];
      document.querySelectorAll<HTMLElement>('[data-file-card="true"][data-node-id]').forEach((el) => {
        const b = el.getBoundingClientRect();
        if (b.left < right && b.right > left && b.top < bottom && b.bottom > top) {
          const id = el.getAttribute('data-node-id');
          if (id) hit.push(id);
        }
      });
      onSelectIds(hit);
    };

    const onUp = () => {
      window.removeEventListener('mousemove', onMove);
      window.removeEventListener('mouseup', onUp);
      setRect(null);
    };

    window.addEventListener('mousemove', onMove);
    window.addEventListener('mouseup', onUp);
  };

  return { rect, onMouseDown };
}
