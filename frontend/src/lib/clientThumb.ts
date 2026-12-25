/**
 * Extracts a 320px WebP thumbnail frame from a local video File purely in browser RAM.
 * Returns null gracefully if the browser cannot decode the codec or times out.
 */
export async function extractVideoThumbWebP(file: File): Promise<Blob | null> {
  const isVideo = file.type.startsWith('video/') || /\.(mp4|mkv|mov|webm|avi|m4v)$/i.test(file.name);
  if (!isVideo) return null;

  const objectUrl = URL.createObjectURL(file);
  try {
    return await new Promise<Blob | null>((resolve) => {
      const video = document.createElement('video');
      video.muted = true;
      video.playsInline = true;
      video.preload = 'metadata';

      const timer = window.setTimeout(() => resolve(null), 5000);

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
        const minEdge = Math.min(w, h);
        const maxEdge = Math.max(w, h);
        let scale = minEdge > 560 ? 560 / minEdge : 1;
        if (maxEdge * scale > 1200) scale = 1200 / maxEdge;
        const canvas = document.createElement('canvas');
        canvas.width = Math.max(1, Math.round(w * scale));
        canvas.height = Math.max(1, Math.round(h * scale));
        const ctx = canvas.getContext('2d');
        if (!ctx) {
          resolve(null);
          return;
        }
        ctx.imageSmoothingEnabled = true;
        ctx.imageSmoothingQuality = 'high';
        ctx.drawImage(video, 0, 0, canvas.width, canvas.height);
        canvas.toBlob((blob) => {
          if (blob) resolve(blob);
          else canvas.toBlob((jb) => resolve(jb), 'image/jpeg', 0.88);
        }, 'image/webp', 0.88);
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

/**
 * Generates a razor-sharp short-edge 560px (max long edge 1200px) WebP thumbnail in browser RAM.
 */
export async function extractImageThumbWebP(file: File): Promise<Blob | null> {
  const isImage = file.type.startsWith('image/') || /\.(jpe?g|png|webp|gif|bmp|avif)$/i.test(file.name);
  if (!isImage) return null;
  try {
    const bmp = await createImageBitmap(file);
    try {
      const minEdge = Math.min(bmp.width, bmp.height);
      const maxEdge = Math.max(bmp.width, bmp.height);
      let scale = minEdge > 560 ? 560 / minEdge : 1;
      if (maxEdge * scale > 1200) scale = 1200 / maxEdge;
      const canvas = document.createElement('canvas');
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
      bmp.close();
    }
  } catch {
    return null;
  }
}
