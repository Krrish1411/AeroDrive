const WINDOWS_RESERVED_RE = /^(con|prn|aux|nul|com[1-9]|lpt[1-9])(\..*)?$/i;

// eslint-disable-next-line no-control-regex
const INVALID_CHARS_RE = /[<>:"/\\|?*\x00-\x1f\x7f]/;

export function validateNodeName(raw: string): string | null {
  const trimmed = raw.trim();
  const byteLen = new TextEncoder().encode(trimmed).length;
  if (
    INVALID_CHARS_RE.test(trimmed) ||
    trimmed === '.' ||
    trimmed === '..' ||
    byteLen > 220
  ) {
    return 'Invalid name — avoid \\ / : * ? " < > | and keep under 220 UTF-8 bytes.';
  }
  if (WINDOWS_RESERVED_RE.test(trimmed)) {
    return 'This name is reserved by Windows. Please choose a different name.';
  }
  return null;
}

export function hasTrailingDot(raw: string): boolean {
  const trimmed = raw.trim();
  return trimmed.length > 0 && trimmed.endsWith('.');
}
