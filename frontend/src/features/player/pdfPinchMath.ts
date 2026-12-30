import type { TouchList } from 'react';

export interface PinchAnchor {
  rx: number;
  ry: number;
  midX: number;
  midY: number;
}

export interface PinchOrigin {
  x: number;
  y: number;
}

export function measureTouchDistance(touches: TouchList): number {
  const dx = touches[0].clientX - touches[1].clientX;
  const dy = touches[0].clientY - touches[1].clientY;
  return Math.hypot(dx, dy);
}

export function computePinchAnchor(
  touches: TouchList,
  el: HTMLElement
): { anchor: PinchAnchor; origin: PinchOrigin } {
  const rect = el.getBoundingClientRect();
  const midX = (touches[0].clientX + touches[1].clientX) / 2 - rect.left;
  const midY = (touches[0].clientY + touches[1].clientY) / 2 - rect.top;
  const x = el.scrollLeft + midX;
  const y = el.scrollTop + midY;
  return {
    anchor: {
      rx: x / Math.max(1, el.scrollWidth),
      ry: y / Math.max(1, el.scrollHeight),
      midX,
      midY,
    },
    origin: { x, y },
  };
}

export function clampPdfZoom(zoom: number): number {
  return Math.min(4.0, Math.max(0.75, zoom));
}
