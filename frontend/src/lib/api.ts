export class ApiError extends Error {
  code: string;
  status: number;
  retryAfterSec: number;

  constructor(status: number, code: string, message: string, retryAfterSec = 0) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
    this.retryAfterSec = retryAfterSec;
  }
}

declare global {
  interface Window {
    __AERODRIVE_CONFIG__?: { apiBaseUrl?: string; token?: string };
  }
}

let apiBaseUrl = 'http://127.0.0.1:18420';
let launchToken = '';
let engineReconnectFn: (() => Promise<boolean>) | null = null;

export function registerEngineReconnect(fn: () => Promise<boolean>): void {
  engineReconnectFn = fn;
}

export function initApiFromRuntime(): void {
  if (typeof window === 'undefined') return;
  const params = new URLSearchParams(window.location.search);
  const injected = window.__AERODRIVE_CONFIG__;
  const base = params.get('api') || injected?.apiBaseUrl || window.location.origin;
  const tok =
    params.get('token') || injected?.token || sessionStorage.getItem('aerodrive_token') || '';
  if (base && /^https?:\/\/(127\.0\.0\.1|localhost)(:\d+)?$/i.test(base)) {
    apiBaseUrl = base.replace(/\/+$/, '');
  }
  if (tok) {
    launchToken = tok;
    sessionStorage.setItem('aerodrive_token', tok);
  }
  if (params.has('token')) {
    params.delete('token');
    const clean = params.toString();
    window.history.replaceState({}, '', `${window.location.pathname}${clean ? `?${clean}` : ''}`);
  }
}
initApiFromRuntime();

export function configureApi(baseUrl: string, token: string): void {
  apiBaseUrl = baseUrl.replace(/\/$/, '');
  launchToken = token;
}

export function getApiBaseUrl(): string {
  return apiBaseUrl;
}

export function getLaunchToken(): string {
  return launchToken;
}

export function buildStreamUrl(drive: 'normal' | 'vault', nodeId: string, ticket?: string): string {
  const base = `${apiBaseUrl}/api/v1/stream/${drive}/${encodeURIComponent(nodeId)}`;
  if (ticket) return `${base}?ticket=${encodeURIComponent(ticket)}`;
  return `${base}?token=${encodeURIComponent(launchToken)}`;
}

export function buildThumbUrl(drive: 'normal' | 'vault', nodeId: string, ticket?: string): string {
  const base = `${apiBaseUrl}/api/v1/thumbs/${drive}/${encodeURIComponent(nodeId)}`;
  if (ticket) return `${base}?ticket=${encodeURIComponent(ticket)}`;
  return `${base}?token=${encodeURIComponent(launchToken)}`;
}

export async function apiRequest<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers);
  if (launchToken) {
    headers.set('Authorization', `Bearer ${launchToken}`);
  }
  if (init.body && typeof init.body === 'string' && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json');
  }

  let res: Response;
  try {
    res = await fetch(`${apiBaseUrl}${path}`, { ...init, headers });
  } catch (err) {
    if (engineReconnectFn && (await engineReconnectFn())) {
      const retryHeaders = new Headers(init.headers);
      if (launchToken) {
        retryHeaders.set('Authorization', `Bearer ${launchToken}`);
      }
      if (init.body && typeof init.body === 'string' && !retryHeaders.has('Content-Type')) {
        retryHeaders.set('Content-Type', 'application/json');
      }
      try {
        res = await fetch(`${apiBaseUrl}${path}`, { ...init, headers: retryHeaders });
      } catch (retryErr) {
        const detail = retryErr instanceof Error ? retryErr.message : 'Network error';
        throw new ApiError(
          0,
          'ENGINE_UNREACHABLE',
          `Cannot reach local AeroDrive engine (${apiBaseUrl}): ${detail}. Restart AeroDrive and try again.`
        );
      }
    } else {
      const detail = err instanceof Error ? err.message : 'Network error';
      throw new ApiError(
        0,
        'ENGINE_UNREACHABLE',
        `Cannot reach local AeroDrive engine (${apiBaseUrl}): ${detail}. Restart AeroDrive and try again.`
      );
    }
  }
  if (!res.ok) {
    let code = 'HTTP_ERROR';
    let message = `Request failed (${res.status})`;
    let retryAfter = 0;
    try {
      const body = (await res.json()) as {
        error?: { code?: string; message?: string; retry_after_sec?: number };
      };
      if (body.error?.code) code = body.error.code;
      if (body.error?.message) message = body.error.message;
      if (body.error?.retry_after_sec) retryAfter = body.error.retry_after_sec;
    } catch {
      // Ignore non-JSON error responses.
    }
    if (res.status === 401 && code === 'SESSION_EXPIRED' && typeof window !== 'undefined') {
      window.dispatchEvent(new CustomEvent('aerodrive:session-expired'));
    }
    throw new ApiError(res.status, code, message, retryAfter);
  }

  if (res.status === 204) {
    return undefined as T;
  }
  return (await res.json()) as T;
}

export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return '0 B';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  let idx = 0;
  let val = bytes;
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024;
    idx++;
  }
  return `${val >= 100 || idx === 0 ? val.toFixed(0) : val.toFixed(2)} ${units[idx]}`;
}

export function formatDuration(seconds: number): string {
  if (!Number.isFinite(seconds) || seconds < 0) return '00:00';
  const s = Math.floor(seconds);
  const m = Math.floor(s / 60);
  const rem = s % 60;
  return `${String(m).padStart(2, '0')}:${String(rem).padStart(2, '0')}`;
}
