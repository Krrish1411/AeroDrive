import { useLayoutEffect, useRef, useState } from 'react';

interface PillRect {
  x: number;
  y: number;
  width: number;
  height: number;
  visible: boolean;
}

export function useSlidingPill<T extends HTMLElement = HTMLDivElement>(triggerKey: string) {
  const containerRef = useRef<T | null>(null);
  const itemRefs = useRef<Record<string, HTMLElement | null>>({});
  const [rect, setRect] = useState<PillRect>({ x: 0, y: 0, width: 0, height: 0, visible: false });

  const registerItem = (key: string) => (el: HTMLElement | null) => {
    itemRefs.current[key] = el;
  };

  useLayoutEffect(() => {
    const measure = () => {
      const container = containerRef.current;
      const target = itemRefs.current[triggerKey];
      if (!container || !target) {
        setRect((prev) => (prev.visible ? { ...prev, visible: false } : prev));
        return;
      }
      const cBox = container.getBoundingClientRect();
      const tBox = target.getBoundingClientRect();
      setRect({
        x: tBox.left - cBox.left,
        y: tBox.top - cBox.top,
        width: tBox.width,
        height: tBox.height,
        visible: tBox.width > 0 && tBox.height > 0,
      });
    };

    measure();
    const ro = new ResizeObserver(measure);
    if (containerRef.current) ro.observe(containerRef.current);
    const active = itemRefs.current[triggerKey];
    if (active) ro.observe(active);

    return () => ro.disconnect();
  }, [triggerKey]);

  const baseWidthRef = useRef(0);
  if (rect.width > 0 && baseWidthRef.current === 0) baseWidthRef.current = rect.width;
  const baseWidth = baseWidthRef.current || rect.width || 1;
  const indicatorStyle: React.CSSProperties = {
    transform: `translate3d(${rect.x}px, ${rect.y}px, 0) scaleX(${rect.width / baseWidth})`,
    transformOrigin: 'left center',
    width: `${baseWidth}px`,
    height: `${rect.height}px`,
    opacity: rect.visible ? 1 : 0,
  };

  return { containerRef, registerItem, indicatorStyle };
}
