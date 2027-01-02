import { apiRequest } from './api';

const INVALID_NAME_CHARS = new Set(['\\', '/', '<', '>', ':', '"', '|', '?', '*']);

export function sanitizeBundleName(raw: string): string {
  let out = '';
  for (const ch of raw) {
    const code = ch.charCodeAt(0);
    out += code <= 0x1f || code === 0x7f || INVALID_NAME_CHARS.has(ch) ? '_' : ch;
  }
  return out.slice(0, 180);
}

export async function computeFileBlake3Hex(file: File, signal?: AbortSignal): Promise<string> {
  const [{ blake3 }, { bytesToHex }] = await Promise.all([
    import('@noble/hashes/blake3.js'),
    import('@noble/hashes/utils.js'),
  ]);
  const hasher = blake3.create({});
  const chunkSize = 1024 * 1024;
  for (let offset = 0; offset < file.size; offset += chunkSize) {
    if (signal?.aborted) throw new DOMException('Aborted', 'AbortError');
    const slice = file.slice(offset, Math.min(offset + chunkSize, file.size));
    const buf = new Uint8Array(await slice.arrayBuffer());
    hasher.update(buf);
  }
  return bytesToHex(hasher.digest());
}

export async function cleanupEmptySubfolders(drive: 'normal' | 'vault', folderIds: string[]): Promise<void> {
  for (let i = folderIds.length - 1; i >= 0; i--) {
    const fid = folderIds[i];
    await apiRequest(
      `/api/v1/nodes/${encodeURIComponent(fid)}?drive=${encodeURIComponent(drive)}&permanent=true`,
      { method: 'DELETE' }
    ).catch(() => {});
  }
}
