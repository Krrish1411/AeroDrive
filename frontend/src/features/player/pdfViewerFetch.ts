export async function readResponseChunksZeroed(
  body: ReadableStream<Uint8Array>,
  total: number,
  isCancelled: () => boolean,
  onProgress: (loaded: number, total: number) => void,
): Promise<Uint8Array> {
  const reader = body.getReader();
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
        chunks.push(value);
        loaded += value.byteLength;
        if (!isCancelled()) onProgress(loaded, total);
      }
    }
    if (isCancelled()) {
      throw new DOMException('Aborted', 'AbortError');
    }
    const data = new Uint8Array(loaded);
    let off = 0;
    for (const c of chunks) {
      data.set(c, off);
      off += c.byteLength;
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
