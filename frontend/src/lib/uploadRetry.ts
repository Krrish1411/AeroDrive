import { ApiError } from './api';

let beforeUnloadBound = false;

function handleBeforeUnload(e: BeforeUnloadEvent): string {
  e.preventDefault();
  e.returnValue = 'Uploads are still in progress.';
  return 'Uploads are still in progress.';
}

export function syncUploadBeforeUnloadGuard(activeCount: number): void {
  if (typeof window === 'undefined' || !window.addEventListener) return;
  if (activeCount > 0 && !beforeUnloadBound) {
    beforeUnloadBound = true;
    window.addEventListener('beforeunload', handleBeforeUnload);
  } else if (activeCount === 0 && beforeUnloadBound) {
    beforeUnloadBound = false;
    window.removeEventListener?.('beforeunload', handleBeforeUnload);
  }
}

export function isRetryableUploadError(err: unknown): boolean {
  if (err instanceof DOMException && err.name === 'AbortError') return false;
  if (err instanceof ApiError) {
    if (err.code === 'ENGINE_UNREACHABLE' || err.code === 'REQUEST_TIMEOUT') return true;
    return err.status === 429 || err.status === 502 || err.status === 503 || err.status === 504;
  }
  return err instanceof TypeError;
}

export async function retryTransientUploadRequest<T>(
  fn: () => Promise<T>,
  signal?: AbortSignal,
  maxRetries = 2
): Promise<T> {
  let attempt = 0;
  while (true) {
    try {
      return await fn();
    } catch (err) {
      if (signal?.aborted || attempt >= maxRetries || !isRetryableUploadError(err)) {
        throw err;
      }
      attempt++;
      const baseMs = 1000 * Math.pow(2, attempt - 1);
      const jitter = 0.75 + Math.random() * 0.5;
      const waitMs = Math.round(baseMs * jitter);
      await new Promise<void>((resolve, reject) => {
        const timer = setTimeout(() => {
          signal?.removeEventListener('abort', onAbort);
          resolve();
        }, waitMs);
        const onAbort = () => {
          clearTimeout(timer);
          reject(new DOMException('Aborted', 'AbortError'));
        };
        signal?.addEventListener('abort', onAbort, { once: true });
      });
    }
  }
}
