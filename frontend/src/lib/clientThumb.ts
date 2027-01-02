import { isAndroidNative, isDesktopPlatform } from './platform';

function isLinuxDesktopWebKit(): boolean {
  if (!isDesktopPlatform() || isAndroidNative() || typeof navigator === 'undefined') {
    return false;
  }
  return /linux/i.test(navigator.userAgent);
}

/**
 * Extracts a 560px WebP thumbnail frame from a local video File purely in browser RAM.
 * Bypassed on Linux Desktop WebKitGTK (GStreamer seek freezes the WebProcess).
 */
export async function extractVideoThumbWebP(file: File): Promise<Blob | null> {
  const isVideo = file.type.startsWith('video/') || /\.(mp4|mkv|mov|webm|avi|m4v)$/i.test(file.name);
  if (!isVideo || isLinuxDesktopWebKit()) return null;

  const objectUrl = URL.createObjectURL(file);
  const video = document.createElement('video');
  video.muted = true;
  video.playsInline = true;
  video.preload = 'auto';
  let timer: number | undefined;
  let loadedFallbackTimer: number | undefined;
  try {
    return await new Promise<Blob | null>((resolve) => {
      let settled = false;
      const done = (val: Blob | null) => {
        if (settled) return;
        settled = true;
        if (timer !== undefined) window.clearTimeout(timer);
        if (loadedFallbackTimer !== undefined) window.clearTimeout(loadedFallbackTimer);
        resolve(val);
      };

      const captureFrame = () => {
        const w = video.videoWidth;
        const h = video.videoHeight;
        if (!w || !h) {
          done(null);
          return;
        }
        const minEdge = Math.min(w, h);
        const maxEdge = Math.max(w, h);
        let scale = minEdge > 560 ? 560 / minEdge : 1;
        if (maxEdge * scale > 1200) scale = 1200 / maxEdge;
        const canvas = document.createElement('canvas');
        canvas.width = Math.max(1, Math.round(w * scale));
        canvas.height = Math.max(1, Math.round(h * scale));
        const ctx = canvas.getContext('2d');
        if (!ctx) {
          canvas.width = 0;
          canvas.height = 0;
          done(null);
          return;
        }
        ctx.imageSmoothingEnabled = true;
        ctx.imageSmoothingQuality = 'high';
        ctx.drawImage(video, 0, 0, canvas.width, canvas.height);
        canvas.toBlob((blob) => {
          if (blob) {
            canvas.width = 0;
            canvas.height = 0;
            done(blob);
            return;
          }
          canvas.toBlob((jpg) => {
            canvas.width = 0;
            canvas.height = 0;
            done(jpg);
          }, 'image/jpeg', 0.85);
        }, 'image/webp', 0.88);
      };

      timer = window.setTimeout(() => done(null), 7000);

      video.onloadedmetadata = () => {
        const targetTime = Number.isFinite(video.duration) && video.duration > 0
          ? Math.min(2, Math.max(0, video.duration * 0.1))
          : 0;
        video.currentTime = targetTime;
      };

      video.onloadeddata = () => {
        if (video.currentTime === 0 && !settled) {
          loadedFallbackTimer = window.setTimeout(() => {
            if (!settled) captureFrame();
          }, 1800);
        }
      };

      video.onseeked = captureFrame;
      video.onerror = () => done(null);
      video.src = objectUrl;
    try { video.load(); } catch { /* ignore */ }
    });
  } finally {
    if (timer !== undefined) window.clearTimeout(timer);
    if (loadedFallbackTimer !== undefined) window.clearTimeout(loadedFallbackTimer);
    video.onloadedmetadata = null;
    video.onloadeddata = null;
    video.onseeked = null;
    video.onerror = null;
    video.src = '';
    try { video.load(); } catch { /* ignore */ }
    URL.revokeObjectURL(objectUrl);
  }
}

/**
 * Generates a razor-sharp short-edge 560px (max long edge 1200px) WebP thumbnail in browser RAM.
 * Uses hardware-friendly resizeWidth decoding for >8 MB images to avoid renderer stalls.
 */
export async function extractImageThumbWebP(file: File): Promise<Blob | null> {
  if (file.type === 'image/svg+xml' || /\.svg$/i.test(file.name)) return null;
  const isImage = file.type.startsWith('image/') || /\.(jpe?g|png|webp|gif|bmp|avif)$/i.test(file.name);
  if (!isImage) return null;
  try {
    const shouldDownscale = isAndroidNative() || file.size > 2 * 1024 * 1024;
    const bmp = shouldDownscale
      ? await createImageBitmap(file, { resizeWidth: 640, resizeQuality: 'medium', imageOrientation: 'from-image' })
      : await createImageBitmap(file, { imageOrientation: 'from-image' });
    const canvas = document.createElement('canvas');
    try {
      const minEdge = Math.min(bmp.width, bmp.height);
      const maxEdge = Math.max(bmp.width, bmp.height);
      if (minEdge <= 0 || bmp.width * bmp.height > 50_000_000 || maxEdge / minEdge > 12) return null;
      let scale = minEdge > 560 ? 560 / minEdge : 1;
      if (maxEdge * scale > 1200) scale = 1200 / maxEdge;
      canvas.width = Math.max(1, Math.round(bmp.width * scale));
      canvas.height = Math.max(1, Math.round(bmp.height * scale));
      const ctx = canvas.getContext('2d');
      if (!ctx) return null;
      ctx.imageSmoothingEnabled = true;
      ctx.imageSmoothingQuality = 'high';
      ctx.drawImage(bmp, 0, 0, canvas.width, canvas.height);
      const webp = await new Promise<Blob | null>((resolve) =>
        canvas.toBlob((blob) => resolve(blob), 'image/webp', 0.88)
      );
      if (webp) return webp;
      return await new Promise<Blob | null>((resolve) =>
        canvas.toBlob((blob) => resolve(blob), 'image/jpeg', 0.88)
      );
    } finally {
      canvas.width = 0;
      canvas.height = 0;
      bmp.close();
    }
  } catch {
    return null;
  }
}

/**
 * Renders page 1 of a local PDF (<= 25 MB) onto an offscreen canvas as a WebP thumbnail.
 */
export async function extractPdfThumbWebP(file: File): Promise<Blob | null> {
  const isPdf = file.type === 'application/pdf' || /\.pdf$/i.test(file.name);
  const maxPdfBytes = isAndroidNative() ? 8 * 1024 * 1024 : 25 * 1024 * 1024;
  if (!isPdf || file.size <= 0 || file.size > maxPdfBytes) return null;
  const canvas = document.createElement('canvas');
  let doc: { destroy: () => Promise<void> } | null = null;
  let loadingTask: { destroy: () => Promise<void> } | null = null;
  let renderTask: { cancel: () => void } | null = null;
  let pdfBytes: Uint8Array | null = null;
  let timer: number | undefined;
  let timedOut = false;
  try {
    const task = (async () => {
      const [pdfjs, workerMod] = await Promise.all([
        import('pdfjs-dist'),
        import('pdfjs-dist/build/pdf.worker.min.mjs?url'),
      ]);
      pdfjs.GlobalWorkerOptions.workerSrc = workerMod.default;
      pdfBytes = new Uint8Array(await file.arrayBuffer());
      if (timedOut) { pdfBytes.fill(0); pdfBytes = null; return null; }
      const lt = pdfjs.getDocument({
        data: pdfBytes,
        useSystemFonts: true,
      });
      loadingTask = lt;
      const loaded = await lt.promise;
      if (timedOut) { void lt.destroy().catch(() => undefined); return null; }
      doc = loaded;
      const page = await loaded.getPage(1);
      if (timedOut) return null;
      const baseVp = page.getViewport({ scale: 1 });
      const scale = Math.min(560 / Math.max(1, baseVp.width), 760 / Math.max(1, baseVp.height));
      const vp = page.getViewport({ scale: Number.isFinite(scale) && scale > 0 ? Math.max(0.01, scale) : 0.01 });
      canvas.width = Math.max(1, Math.round(vp.width));
      canvas.height = Math.max(1, Math.round(vp.height));
      const ctx = canvas.getContext('2d');
      if (!ctx) return null;
      ctx.fillStyle = '#ffffff';
      ctx.fillRect(0, 0, canvas.width, canvas.height);
      const rt = page.render({ canvasContext: ctx, viewport: vp, canvas });
      renderTask = rt;
      await rt.promise;
      if (timedOut) return null;
      const webp = await new Promise<Blob | null>((resolve) =>
        canvas.toBlob((b) => resolve(b), 'image/webp', 0.84)
      );
      if (webp) return webp;
      return await new Promise<Blob | null>((resolve) =>
        canvas.toBlob((b) => resolve(b), 'image/jpeg', 0.84)
      );
    })();
    const timeout = new Promise<null>((resolve) => {
      timer = window.setTimeout(() => {
        timedOut = true;
        try { (renderTask as { cancel: () => void } | null)?.cancel(); } catch { /* ignore */ }
        resolve(null);
      }, 6500);
    });
    return await Promise.race([task, timeout]);
  } catch {
    return null;
  } finally {
    if (timer !== undefined) window.clearTimeout(timer);
    try { (renderTask as { cancel: () => void } | null)?.cancel(); } catch { /* ignore */ }
    renderTask = null;
    canvas.width = 0;
    canvas.height = 0;
    if (pdfBytes) {
      (pdfBytes as Uint8Array).fill(0);
      pdfBytes = null;
    }
    if (loadingTask) void (loadingTask as { destroy: () => Promise<void> }).destroy().catch(() => undefined);
    if (doc) void (doc as { destroy: () => Promise<void> }).destroy().catch(() => undefined);
  }
}
