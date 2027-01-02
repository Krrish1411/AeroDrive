import { useCallback, useEffect, useState } from 'react';
import { formatUserError } from '../../lib/formatUserError';
import { buildTicketedStreamUrl, fetchStreamTicket } from '../../lib/streamTickets';
import type { DriveType } from '../../lib/types';

export interface MediaStreamTicketState {
  inlineUrl: string | null;
  externalUrl: string | null;
  externalTicket: string | null;
  loading: boolean;
  error: string | null;
  retry: () => void;
  refreshInline: () => Promise<void>;
  refreshTicket: () => Promise<string>;
  ensureExternalUrl: () => Promise<string>;
}

/**
 * Manages scoped HMAC stream tickets for MediaPlayerModal without ever falling back
 * to the non-expiring master launchToken (?token=...). Relies on lazy 401 refresh
 * (no disruptive 115-minute <video src> swap) and 2-hour inline ticket TTL.
 */
export function useMediaStreamTicket(
  drive: DriveType,
  nodeId: string,
  options?: { enabled?: boolean }
): MediaStreamTicketState {
  const enabled = options?.enabled !== false;
  const [inlineState, setInlineState] = useState<{ nodeId: string; token: string } | null>(null);
  const [externalState, setExternalState] = useState<{ nodeId: string; token: string } | null>(null);
  const [errorState, setErrorState] = useState<{ nodeId: string; message: string } | null>(null);
  const [settledNodeId, setSettledNodeId] = useState<string | null>(null);
  const [retryNonce, setRetryNonce] = useState(0);

  useEffect(() => {
    if (!enabled) {
      setSettledNodeId(nodeId);
      setErrorState(null);
      return;
    }
    let active = true;
    const targetId = nodeId;
    setErrorState(null);
    void fetchStreamTicket(drive, targetId, 'inline')
      .then((token) => {
        if (!active) return;
        setInlineState({ nodeId: targetId, token });
        setErrorState(null);
      })
      .catch((err) => {
        if (!active) return;
        const message = formatUserError(err, 'Unable to create secure stream link.');
        setErrorState({ nodeId: targetId, message });
      })
      .finally(() => {
        if (active) setSettledNodeId(targetId);
      });

    void fetchStreamTicket(drive, targetId, 'external')
      .then((token) => {
        if (active) setExternalState({ nodeId: targetId, token });
      })
      .catch(() => undefined);

    return () => {
      active = false;
    };
  }, [drive, nodeId, retryNonce, enabled]);

  const inlineTicket = inlineState?.nodeId === nodeId ? inlineState.token : null;
  const externalTicket = externalState?.nodeId === nodeId ? externalState.token : null;
  const error = errorState?.nodeId === nodeId ? errorState.message : null;
  const loading = settledNodeId !== nodeId && !inlineTicket && !error;

  const refreshTicket = useCallback(async () => {
    const token = await fetchStreamTicket(drive, nodeId, 'inline', true);
    setInlineState({ nodeId, token });
    setErrorState(null);
    return token;
  }, [drive, nodeId]);

  const refreshInline = useCallback(async () => {
    await refreshTicket();
  }, [refreshTicket]);

  const ensureExternalUrl = useCallback(async () => {
    const token = externalTicket ?? (await fetchStreamTicket(drive, nodeId, 'external'));
    if (!externalTicket) {
      setExternalState({ nodeId, token });
    }
    return buildTicketedStreamUrl(drive, nodeId, token);
  }, [drive, nodeId, externalTicket]);

  const retry = useCallback(() => {
    setSettledNodeId(null);
    setErrorState(null);
    setRetryNonce((n) => n + 1);
  }, []);

  return {
    inlineUrl: inlineTicket ? buildTicketedStreamUrl(drive, nodeId, inlineTicket) : null,
    externalUrl: externalTicket ? buildTicketedStreamUrl(drive, nodeId, externalTicket) : null,
    externalTicket,
    loading,
    error,
    retry,
    refreshInline,
    refreshTicket,
    ensureExternalUrl,
  };
}
