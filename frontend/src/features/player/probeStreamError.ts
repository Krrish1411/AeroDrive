export type StreamErrorKind =
  | 'refresh_ticket'
  | 'auth_locked'
  | 'not_found'
  | 'rate_limited'
  | 'server_error'
  | 'unsupported';

export async function probeStreamError(
  url: string,
  signal: AbortSignal,
  canRefreshTicket: boolean
): Promise<StreamErrorKind> {
  try {
    const res = await fetch(url, {
      method: 'GET',
      headers: { Range: 'bytes=0-0' },
      signal,
    });
    void res.body?.cancel().catch(() => undefined);
    if ((res.status === 401 || res.status === 403) && canRefreshTicket) return 'refresh_ticket';
    if (res.status === 401 || res.status === 403 || res.status === 423) return 'auth_locked';
    if (res.status === 404) return 'not_found';
    if (res.status === 429) return 'rate_limited';
    if (res.status >= 500) return 'server_error';
    return 'unsupported';
  } catch {
    return signal.aborted ? 'unsupported' : 'server_error';
  }
}
