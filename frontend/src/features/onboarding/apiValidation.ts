export const TELEGRAM_API_HASH_RE = /^[0-9a-fA-F]{32}$/;

export function isValidTelegramApiHash(value: string): boolean {
  return TELEGRAM_API_HASH_RE.test(value.trim());
}
