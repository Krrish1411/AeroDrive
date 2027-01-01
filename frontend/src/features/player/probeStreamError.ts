export type StreamErrorKind = 'refresh_ticket' | 'vault_locked' | 'unavailable' | 'unsupported';

export async function probeStreamError(
  url: string,
  signal: AbortSignal,
  canRefreshTicket: boolean
): Promise<StreamErrorKind> {
  try {
    const res = await fetch(url, { method: 'HEAD', signal });
    if ((res.status === 401 || res.status === 403) && canRefreshTicket) return 'refresh_ticket';
    if (res.status === 423) return 'vault_locked';
    if (res.status === 502 || res.status === 503) return 'unavailable';
    return 'unsupported';
  } catch {
    return 'unsupported';
  }
}
