import { apiRequest, getApiBaseUrl } from './api';
import type { DriveType } from './types';

interface CachedTicket {
  ticket: string;
  expiresAtMs: number;
}

const ticketCache = new Map<string, CachedTicket>();
const REFRESH_MARGIN_MS = 60_000;
const MAX_TICKETS = 200;

function pruneTicketCache(now: number): void {
  for (const [k, v] of ticketCache) {
    if (v.expiresAtMs - now <= REFRESH_MARGIN_MS) ticketCache.delete(k);
  }
  while (ticketCache.size >= MAX_TICKETS) {
    const oldestKey = ticketCache.keys().next().value;
    if (oldestKey === undefined) break;
    ticketCache.delete(oldestKey);
  }
}

export function buildTicketedStreamUrl(drive: DriveType, nodeId: string, ticket: string): string {
  const base = getApiBaseUrl();
  return `${base}/api/v1/stream/${drive}/${encodeURIComponent(nodeId)}?ticket=${encodeURIComponent(ticket)}`;
}

export function clearStreamTicketCache(): void {
  ticketCache.clear();
}

export type StreamTicketPurpose = 'inline' | 'external';

export async function fetchStreamTicket(
  drive: DriveType,
  nodeId: string,
  purpose: StreamTicketPurpose = 'inline',
  forceRefresh = false,
): Promise<string> {
  const key = `${drive}:${nodeId}:${purpose}`;
  const now = Date.now();
  const cached = ticketCache.get(key);
  if (!forceRefresh && cached && cached.expiresAtMs - now > REFRESH_MARGIN_MS) {
    return cached.ticket;
  }
  const res = await apiRequest<{ ticket: string; expires_at: number }>('/api/v1/stream/ticket', {
    method: 'POST',
    body: JSON.stringify({ drive, node_id: nodeId, purpose }),
  });
  const defaultTtlSec = purpose === 'external' ? 4 * 3600 : 7200;
  const expiresAtMs = (res.expires_at ?? Math.floor(now / 1000) + defaultTtlSec) * 1000;
  pruneTicketCache(now);
  ticketCache.set(key, { ticket: res.ticket, expiresAtMs });
  return res.ticket;
}
