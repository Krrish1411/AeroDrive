export function formatNativeTransferError(err: unknown, fallback: string): string {
  const raw = err instanceof Error ? err.message : typeof err === 'string' ? err : '';
  const trimmed = raw.trim();
  if (!trimmed) return fallback;
  const lower = trimmed.toLowerCase();
  if (lower.includes('cancel')) return 'Transfer cancelled';
  if (lower.includes('engine_not_ready')) {
    return 'AeroDrive engine is starting up — please retry in a moment.';
  }
  if (lower.includes('storage_permission_denied')) {
    return 'Storage permission is required to save to Downloads.';
  }
  if (lower.includes('mediastore_insert_failed')) {
    return 'Could not create file in Downloads.';
  }
  const stripped = trimmed.replace(/^(folder_upload_error|upload_error|download_error|folder_scan_error):\s*/i, '').trim();
  return stripped || fallback;
}
