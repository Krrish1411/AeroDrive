import { useCallback, useEffect, useRef, useState, type CSSProperties } from 'react';

export function useSlidingPill(activeKey: string) {
  const containerRef = useRef<HTMLDivElement | null>(null);
  const itemsRef = useRef<Record<string, HTMLButtonElement | null>>({});
  const [pillStyle, setPillStyle] = useState<CSSProperties>({ opacity: 0 });

  const registerItem = useCallback(
    (key: string) => (el: HTMLButtonElement | null) => {
      itemsRef.current[key] = el;
    },
    []
  );

  const measure = useCallback(() => {
    const el = itemsRef.current[activeKey];
    if (!el) return;
    setPillStyle({
      opacity: 1,
      width: `${el.offsetWidth}px`,
      height: `${el.offsetHeight}px`,
      transform: `translate3d(${el.offsetLeft}px, ${el.offsetTop}px, 0)`,
      transition:
        'transform 220ms var(--ease-pill), width 220ms var(--ease-pill), height 220ms var(--ease-pill)',
    });
  }, [activeKey]);

  useEffect(() => {
    measure();
    const container = containerRef.current;
    if (!container || typeof ResizeObserver === 'undefined') return;
    const ro = new ResizeObserver(measure);
    ro.observe(container);
    return () => ro.disconnect();
  }, [measure]);

  return { containerRef, registerItem, pillStyle };
}
