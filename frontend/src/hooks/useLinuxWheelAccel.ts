import { useEffect, type RefObject } from 'react';
import { isDesktopPlatform } from '../lib/platform';

export function useLinuxWheelAccel(scrollRef: RefObject<HTMLElement | null>): void {
  useEffect(() => {
    if (!isDesktopPlatform() || typeof window === 'undefined') return;
    if (window.matchMedia('(pointer: coarse)').matches) return;
    const el = scrollRef.current;
    if (!el) return;

    let lastWheelMs = 0;
    let ramp = 1;

    const onWheel = (e: WheelEvent) => {
      if (e.deltaY === 0 || e.ctrlKey || e.metaKey) return;
      if (Math.abs(e.deltaX) > Math.abs(e.deltaY)) return;

      const now = performance.now();
      const dt = now - lastWheelMs;
      lastWheelMs = now;

      let mult = 1;
      if (dt > 120) {
        ramp = 1;
        mult = 1;
      } else if (dt > 45) {
        ramp = 1.8;
        mult = 1.8;
      } else {
        ramp = Math.min(3.2, ramp + 0.35);
        mult = ramp;
      }

      const deltaPx =
        e.deltaMode === 1 ? e.deltaY * 32 : e.deltaMode === 2 ? e.deltaY * el.clientHeight : e.deltaY;
      el.scrollTop += deltaPx * mult;
      e.preventDefault();
    };

    el.addEventListener('wheel', onWheel, { passive: false });
    return () => el.removeEventListener('wheel', onWheel);
  }, [scrollRef]);
}
