/**
 * Draws a transparent DPR-scaled rounded pill onto an offscreen canvas for
 * dataTransfer.setDragImage so WebKitGTK never rasterizes grey corner boxes.
 */
export function createDragGhostCanvas(label: string, isFolder: boolean): HTMLCanvasElement {
  const canvas = document.createElement('canvas');
  const ctx = canvas.getContext('2d');
  const dpr = Math.min(typeof window !== 'undefined' ? window.devicePixelRatio || 1 : 1, 2);
  const h = 34;
  if (!ctx) {
    canvas.width = 120;
    canvas.height = h;
    return canvas;
  }
  const font = '600 12px system-ui, -apple-system, sans-serif';
  ctx.font = font;
  const maxTextW = 190;
  let display = label;
  if (ctx.measureText(display).width > maxTextW) {
    while (display.length > 3 && ctx.measureText(`${display}…`).width > maxTextW) {
      display = display.slice(0, -1);
    }
    display = `${display}…`;
  }
  const textW = ctx.measureText(display).width;
  const w = Math.max(110, Math.min(240, Math.ceil(textW + 40)));
  canvas.width = Math.round(w * dpr);
  canvas.height = Math.round(h * dpr);
  canvas.style.cssText = `position:fixed;left:-9999px;top:-9999px;width:${w}px;height:${h}px;pointer-events:none;`;
  ctx.scale(dpr, dpr);
  ctx.clearRect(0, 0, w, h);

  ctx.beginPath();
  ctx.roundRect(1, 1, w - 2, h - 2, 10);
  ctx.fillStyle = '#131A26';
  ctx.fill();
  ctx.lineWidth = 1.5;
  ctx.strokeStyle = isFolder ? 'rgba(0, 212, 255, 0.7)' : 'rgba(0, 212, 255, 0.55)';
  ctx.stroke();

  ctx.beginPath();
  ctx.arc(16, h / 2, 4, 0, Math.PI * 2);
  ctx.fillStyle = isFolder ? '#38bdf8' : '#34d399';
  ctx.fill();

  ctx.font = font;
  ctx.fillStyle = '#F0F4F8';
  ctx.textBaseline = 'middle';
  ctx.fillText(display, 28, h / 2 + 0.5);
  return canvas;
}
