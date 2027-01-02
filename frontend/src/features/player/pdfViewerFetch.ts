export async function readResponseChunksZeroed(
  body: ReadableStream<Uint8Array>,
  total: number,
  isCancelled: () => boolean,
  onProgress: (loaded: number, total: number) => void,
): Promise<Uint8Array> {
  const reader = body.getReader();
  const hasKnownTotal = Number.isFinite(total) && total > 0;
  const direct = hasKnownTotal ? new Uint8Array(total) : null;
  const chunks: Uint8Array[] = [];
  let loaded = 0;
  try {
    while (true) {
      if (isCancelled()) {
        await reader.cancel().catch(() => undefined);
        throw new DOMException('Aborted', 'AbortError');
      }
      const { done, value } = await reader.read();
      if (done) break;
      if (value) {
        if (direct && loaded + value.byteLength <= direct.byteLength) {
          direct.set(value, loaded);
          value.fill(0);
        } else {
          chunks.push(value);
        }
        loaded += value.byteLength;
        if (!isCancelled()) onProgress(loaded, total);
      }
    }
    if (isCancelled()) {
      direct?.fill(0);
      throw new DOMException('Aborted', 'AbortError');
    }
    if (direct && chunks.length === 0) {
      if (loaded === direct.byteLength) return direct;
      const out = direct.slice(0, loaded);
      direct.fill(0);
      return out;
    }
    const data = new Uint8Array(loaded);
    let off = 0;
    if (direct && direct.byteLength > 0) {
      const prefixLen = Math.min(loaded - chunks.reduce((a, c) => a + c.byteLength, 0), direct.byteLength);
      if (prefixLen > 0) {
        data.set(direct.subarray(0, prefixLen), 0);
        direct.fill(0);
        off = prefixLen;
      }
    }
    for (const c of chunks) {
      data.set(c, off);
      off += c.byteLength;
      c.fill(0);
    }
    return data;
  } finally {
    for (const c of chunks) {
      c.fill(0);
    }
  }
}

export function isAuthTicketError(err: unknown): boolean {
  if (!err || typeof err !== 'object') return false;
  const status = (err as { status?: number }).status;
  if (status === 401 || status === 403) return true;
  const msg = String((err as { message?: string }).message ?? '');
  return /\b(401|403)\b/.test(msg);
}
