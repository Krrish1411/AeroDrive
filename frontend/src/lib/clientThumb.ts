/**
 * Extracts a 320px WebP thumbnail frame from a local video File purely in browser RAM.
 * Returns null gracefully if the browser cannot decode the codec or times out.
 */
export async function extractVideoThumbWebP(file: File): Promise<Blob | null> {
  if (!file.type.startsWith('video/')) return null;

  const objectUrl = URL.createObjectURL(file);
  try {
    return await new Promise<Blob | null>((resolve) => {
      const video = document.createElement('video');
      video.muted = true;
      video.playsInline = true;
      video.preload = 'metadata';

      const timer = window.setTimeout(() => resolve(null), 2500);

      video.onloadedmetadata = () => {
        const targetTime = Math.min(2, Math.max(0, (video.duration || 0) * 0.1));
        video.currentTime = targetTime;
      };

      video.onseeked = () => {
        window.clearTimeout(timer);
        const w = video.videoWidth;
        const h = video.videoHeight;
        if (!w || !h) {
          resolve(null);
          return;
        }
        const scale = Math.min(1, 320 / Math.max(w, h));
        const canvas = document.createElement('canvas');
        canvas.width = Math.max(1, Math.round(w * scale));
        canvas.height = Math.max(1, Math.round(h * scale));
        const ctx = canvas.getContext('2d');
        if (!ctx) {
          resolve(null);
          return;
        }
        ctx.drawImage(video, 0, 0, canvas.width, canvas.height);
        canvas.toBlob((blob) => resolve(blob), 'image/webp', 0.78);
      };

      video.onerror = () => {
        window.clearTimeout(timer);
        resolve(null);
      };

      video.src = objectUrl;
    });
  } finally {
    URL.revokeObjectURL(objectUrl);
  }
}
