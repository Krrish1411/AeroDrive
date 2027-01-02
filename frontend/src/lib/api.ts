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

const DEFAULT_API_TIMEOUT_MS = 20_000;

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
  // Only trust injected native IPC config or same-origin — ignore arbitrary ?api= query redirects.
  const base = injected?.apiBaseUrl || window.location.origin;
  const tok = injected?.token || params.get('token') || '';
  if (base && /^https?:\/\/(127\.0\.0\.1|localhost)(:\d+)?$/i.test(base)) {
    apiBaseUrl = base.replace(/\/+$/, '');
  }
  if (tok) {
    launchToken = tok;
  }
  try {
    sessionStorage?.removeItem?.('aerodrive_token');
  } catch {
    // Ignore storage access errors in restricted contexts.
  }
  if (params.has('token') || params.has('api')) {
    params.delete('token');
    params.delete('api');
    const clean = params.toString();
    window.history?.replaceState?.({}, '', `${window.location.pathname}${clean ? `?${clean}` : ''}`);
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
  if (!ticket) return '';
  return `${apiBaseUrl}/api/v1/stream/${drive}/${encodeURIComponent(nodeId)}?ticket=${encodeURIComponent(ticket)}`;
}

export function buildThumbUrl(drive: 'normal' | 'vault', nodeId: string, ticket?: string): string {
  if (!ticket) return '';
  return `${apiBaseUrl}/api/v1/thumbs/${drive}/${encodeURIComponent(nodeId)}?ticket=${encodeURIComponent(ticket)}`;
}

export function buildAuthedStreamPath(drive: 'normal' | 'vault', nodeId: string): string {
  return `${apiBaseUrl}/api/v1/stream/${drive}/${encodeURIComponent(nodeId)}`;
}

export function buildAuthedThumbPath(drive: 'normal' | 'vault', nodeId: string, query?: string): string {
  return `${apiBaseUrl}/api/v1/thumbs/${drive}/${encodeURIComponent(nodeId)}${query ? `?${query}` : ''}`;
}

function buildAuthHeaders(init: RequestInit): Headers {
  const headers = new Headers(init.headers);
  if (launchToken) {
    headers.set('Authorization', `Bearer ${launchToken}`);
  }
  if (init.body && typeof init.body === 'string' && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json');
  }
  return headers;
}

async function fetchWithDefaultTimeout(url: string, init: RequestInit, headers: Headers): Promise<Response> {
  if (init.signal) {
    return fetch(url, { ...init, headers });
  }
  const ctrl = new AbortController();
  let timedOut = false;
  const timer = setTimeout(() => {
    timedOut = true;
    ctrl.abort();
  }, DEFAULT_API_TIMEOUT_MS);
  try {
    return await fetch(url, { ...init, headers, signal: ctrl.signal });
  } catch (err) {
    if (timedOut) {
      throw new ApiError(0, 'REQUEST_TIMEOUT', 'Request timed out. Check your connection and retry.');
    }
    throw err;
  } finally {
    clearTimeout(timer);
  }
}

export async function apiRequest<T>(path: string, init: RequestInit = {}): Promise<T> {
  let res: Response;
  try {
    res = await fetchWithDefaultTimeout(`${apiBaseUrl}${path}`, init, buildAuthHeaders(init));
  } catch (firstErr) {
    if (firstErr instanceof ApiError && firstErr.code === 'REQUEST_TIMEOUT') {
      throw firstErr;
    }
    if (engineReconnectFn && (await engineReconnectFn())) {
      try {
        res = await fetchWithDefaultTimeout(`${apiBaseUrl}${path}`, init, buildAuthHeaders(init));
      } catch (retryErr) {
        if (retryErr instanceof ApiError && retryErr.code === 'REQUEST_TIMEOUT') throw retryErr;
        throw new ApiError(0, 'ENGINE_UNREACHABLE', 'Cannot reach AeroDrive engine. Please wait a moment and retry.');
      }
    } else {
      throw new ApiError(0, 'ENGINE_UNREACHABLE', 'Cannot reach AeroDrive engine. Please wait a moment and retry.');
    }
  }
  if (!res.ok) {
    let code = 'HTTP_ERROR';
    let message = `Request failed (${res.status})`;
    let retryAfter = 0;
    try {
      const body = (await res.json()) as {
        error?: string | { code?: string; message?: string; retry_after_sec?: number };
      };
      if (typeof body.error === 'string' && body.error.trim()) {
        message = body.error;
      } else if (body.error && typeof body.error === 'object') {
        if (body.error.code) code = body.error.code;
        if (body.error.message) message = body.error.message;
        if (body.error.retry_after_sec) retryAfter = body.error.retry_after_sec;
      }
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
