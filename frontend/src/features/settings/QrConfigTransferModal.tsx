import { useCallback, useEffect, useRef, useState } from 'react';
import { useAnimatedPresence } from '../../hooks/useAnimatedPresence';
import { formatUserError } from '../../lib/formatUserError';
import { useFocusTrap } from '../../hooks/useFocusTrap';
import { Download, QrCode, Upload, X } from 'lucide-react';
import { isAeroConfigFileName, saveAeroConfigBytes } from './configExportHelper';
import { apiRequest } from '../../lib/api';
import { useDriveStore } from '../../stores/useDriveStore';
import { useTransferStore } from '../../stores/useTransferStore';
import { useUiStore } from '../../stores/useUiStore';
import { useVaultStore } from '../../stores/useVaultStore';
import type { AppConfigDTO } from '../../lib/types';

interface QrConfigTransferModalProps {
  onClose: () => void;
}

export default function QrConfigTransferModal({ onClose }: QrConfigTransferModalProps) {
  const [tab, setTab] = useState<'export' | 'import'>('export');
  const [passphrase, setPassphrase] = useState('');
  const [pastedPayload, setPastedPayload] = useState('');
  const [qrDataUrl, setQrDataUrl] = useState<string | null>(null);
  const [status, setStatus] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const busyRef = useRef(false);
  const closeTimerRef = useRef<number | null>(null);
  const dialogRef = useRef<HTMLDivElement | null>(null);
  const pickerFocusRef = useRef<(() => void) | null>(null);
  useFocusTrap(dialogRef, true);
  useEffect(() => () => {
    if (pickerFocusRef.current) { window.removeEventListener('focus', pickerFocusRef.current); pickerFocusRef.current = null; }
    if (closeTimerRef.current !== null) { window.clearTimeout(closeTimerRef.current); closeTimerRef.current = null; }
  }, []);
  const markFilePickerOpened = useVaultStore((s) => s.markFilePickerOpened);
  const markFilePickerClosed = useVaultStore((s) => s.markFilePickerClosed);
  const passphraseValid = passphrase.length >= 8;

  const switchTab = (next: 'export' | 'import') => {
    if (busyRef.current || busy) return;
    setTab(next);
    setPassphrase('');
    setError(null);
    setStatus(null);
    setQrDataUrl(null);
  };

  const [closing, setClosing] = useState(false);
  const { rendered, exiting } = useAnimatedPresence(!closing);
  const handleClose = useCallback(() => {
    setPassphrase('');
    setClosing(true);
    if (closeTimerRef.current !== null) window.clearTimeout(closeTimerRef.current);
    closeTimerRef.current = window.setTimeout(() => {
      closeTimerRef.current = null;
      onClose();
    }, 120);
  }, [onClose]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape') handleClose(); };
    const onBack = (e: Event) => { e.preventDefault(); handleClose(); };
    window.addEventListener('keydown', onKey);
    window.addEventListener('aerodrive:close-local-overlays', onBack);
    return () => { window.removeEventListener('keydown', onKey); window.removeEventListener('aerodrive:close-local-overlays', onBack); };
  }, [handleClose]);

  const requestExport = async (format: 'qr' | 'file') => {
    return apiRequest<{ envelope_b64?: string; qr_chunks?: string[] }>('/api/v1/config/export', {
      method: 'POST',
      body: JSON.stringify({
        passphrase,
        include_bots: true,
        include_api_creds: true,
        format,
      }),
    });
  };

  const handleExportQR = async () => {
    if (busyRef.current || busy) return;
    if (!passphraseValid) {
      setError('Minimum 8 characters required.');
      return;
    }
    busyRef.current = true;
    setBusy(true);
    setError(null);
    setStatus(null);
    try {
      const res = await requestExport('qr');
      const chunk = res.qr_chunks?.[0] || res.envelope_b64;
      if (!chunk) {
        setError('Export returned an empty payload.');
        return;
      }
      if (chunk.length > 2900) {
        setQrDataUrl(null);
        setError('Config is too large for a single QR code. Use "Download .aeroconfig File" instead.');
        return;
      }
      const { default: QRCode } = await import('qrcode');
      setQrDataUrl(await QRCode.toDataURL(chunk, { width: 220, margin: 1 }));
      setStatus('Local-only config QR generated (sessions strictly excluded).');
      setPassphrase('');
    } catch (err) {
      setError(formatUserError(err, 'Export failed'));
    } finally {
      busyRef.current = false;
      setBusy(false);
    }
  };

  const handleDownloadFile = async () => {
    if (busyRef.current || busy) return;
    if (!passphraseValid) {
      setError('Minimum 8 characters required.');
      return;
    }
    busyRef.current = true;
    setBusy(true);
    setError(null);
    setStatus(null);
    try {
      const res = await requestExport('file');
      const b64 = res.envelope_b64 || res.qr_chunks?.[0];
      if (!b64) {
        setError('Export returned an empty file.');
        return;
      }
      const msg = await saveAeroConfigBytes(b64, 'aerodrive-backup.aeroconfig');
      setStatus(msg);
      useUiStore.getState().showToast(msg);
      setPassphrase('');
    } catch (err) {
      setError(formatUserError(err, 'File export failed'));
    } finally {
      busyRef.current = false;
      setBusy(false);
    }
  };

  const applyImportedPayload = async (payloadB64: string) => {
    const importRes = await apiRequest<{ imported: boolean; session_reset?: boolean }>('/api/v1/config/import', {
      method: 'POST',
      body: JSON.stringify({ passphrase, payload_b64: payloadB64 }),
    });
    if (importRes.session_reset) {
      const [{ wipeVaultBiometric }, { clearStreamTicketCache }] = await Promise.all([import('../../lib/vaultBiometric'), import('../../lib/streamTickets')]);
      await wipeVaultBiometric().catch(() => undefined); clearStreamTicketCache();
      useUiStore.getState().showToast('API credentials changed — please sign in to Telegram again.');
      window.location.reload();
      return;
    }
    const cfg = await apiRequest<AppConfigDTO>('/api/v1/config').catch(() => null);
    if (cfg) {
      if (cfg.theme) useUiStore.getState().setTheme(cfg.theme);
      if (cfg.accent_color) useUiStore.getState().setAccentColor(cfg.accent_color);
      if (cfg.custom_shortcuts) useUiStore.getState().setCustomShortcuts(cfg.custom_shortcuts);
      if (cfg.default_view === 'grid' || cfg.default_view === 'list') useDriveStore.getState().setViewMode(cfg.default_view);
      if (cfg.ram_cap_mb > 0) useTransferStore.getState().setRamCapMB(cfg.ram_cap_mb);
      if (typeof cfg.vault_lock_on_blur === 'boolean') useVaultStore.getState().setLockOnBlur(cfg.vault_lock_on_blur);
      if (typeof cfg.vault_auto_lock_minutes === 'number') useVaultStore.getState().setAutoLockSec(cfg.vault_auto_lock_minutes * 60);
    }
    setStatus('Config restored — all settings applied!');
    useUiStore.getState().showToast('Config restored — all settings applied!');
    setError(null); setPassphrase(''); setPastedPayload('');
  };

  const handleImportPasted = async () => {
    if (!passphrase.trim() || !pastedPayload.trim()) { setError('Enter both passphrase and pasted QR payload.'); return; }
    setBusy(true); setError(null);
    try { await applyImportedPayload(pastedPayload.trim()); }
    catch (err) { setError(formatUserError(err, 'Import failed')); }
    finally { setBusy(false); }
  };

  const handleImportFile = async (e: React.ChangeEvent<HTMLInputElement>) => {
    markFilePickerClosed();
    const file = e.target.files?.[0];
    if (!file) return;
    setBusy(true);
    setError(null);
    try {
      if (!passphrase.trim()) { setError('Enter the export passphrase before selecting the .aeroconfig file.'); return; }
      if (!isAeroConfigFileName(file.name)) { setError('Please select a valid .aeroconfig file.'); return; }
      if (file.size > 2 * 1024 * 1024) { setError('Backup file exceeds 2 MB limit.'); return; }
      const buf = new Uint8Array(await file.arrayBuffer());
      let bin = '';
      for (const byte of buf) bin += String.fromCharCode(byte);
      await applyImportedPayload(btoa(bin));
    } catch (err) { setError(formatUserError(err, 'Import failed')); }
    finally { setBusy(false); e.target.value = ''; }
  };

  if (!rendered) return null;
  return (
    <div className={`fixed inset-0 z-[var(--z-modal)] flex items-center justify-center aero-modal-backdrop pt-[max(0.75rem,env(safe-area-inset-top,0px))] pl-[max(0.75rem,env(safe-area-inset-left,0px))] pr-[max(0.75rem,env(safe-area-inset-right,0px))] pb-[calc(0.75rem+max(env(safe-area-inset-bottom,0px),var(--aero-kb-inset,0px)))] ${exiting ? 'aero-backdrop-exit pointer-events-none' : ''}`}>
      <div ref={dialogRef} role="dialog" aria-modal="true" aria-labelledby="qr-config-modal-title" className={`aero-modal rounded-2xl w-full max-w-md max-h-[96%] overflow-y-auto ${exiting ? 'aero-exit pointer-events-none' : 'aero-modal-pop'}`}>
        <div className="aero-modal-header flex items-center justify-between px-5 py-4 border-b border-[var(--border-subtle)]">
          <div className="flex items-center gap-2">
            <QrCode className="w-5 h-5 text-drive" />
            <h2 id="qr-config-modal-title" className="text-base font-semibold">Transfer Bots &amp; Config</h2>
          </div>
          <button type="button" onClick={handleClose} aria-label="Close" className="min-h-[44px] min-w-[44px] md:min-h-[36px] md:min-w-[36px] rounded-lg hover:bg-hover inline-flex items-center justify-center text-ink-2">
            <X className="w-4 h-4" />
          </button>
        </div>

        <div className="p-5 space-y-4">
          <div
            role="tablist"
            aria-label="Config transfer mode"
            onKeyDown={(e) => {
              if (e.key === 'ArrowLeft' || e.key === 'ArrowRight') {
                e.preventDefault(); const next = tab === 'export' ? 'import' : 'export'; switchTab(next);
                document.getElementById(next === 'export' ? 'qr-cfg-tab-export' : 'qr-cfg-tab-import')?.focus();
              }
            }}
            className="grid grid-cols-2 gap-1 p-1 rounded-xl bg-elevated"
          >
            <button id="qr-cfg-tab-export" type="button" role="tab" aria-selected={tab === 'export'} aria-controls="qr-cfg-panel" tabIndex={tab === 'export' ? 0 : -1} onClick={() => switchTab('export')} className={`min-h-[44px] md:min-h-[36px] rounded-lg text-xs font-medium ${tab === 'export' ? 'bg-[var(--accent-drive-soft)] text-drive' : 'text-ink-2'}`}>Export Local</button>
            <button id="qr-cfg-tab-import" type="button" role="tab" aria-selected={tab === 'import'} aria-controls="qr-cfg-panel" tabIndex={tab === 'import' ? 0 : -1} onClick={() => switchTab('import')} className={`min-h-[44px] md:min-h-[36px] rounded-lg text-xs font-medium ${tab === 'import' ? 'bg-[var(--accent-drive-soft)] text-drive' : 'text-ink-2'}`}>Import .aeroconfig</button>
          </div>
          <div className="space-y-1">
            <input type="password" aria-label="Temporary transfer passphrase" value={passphrase} onChange={(e) => setPassphrase(e.target.value)} placeholder="Temporary transfer passphrase (min 8 chars)" className="w-full min-h-[46px] px-3.5 rounded-xl bg-elevated border border-[var(--border-subtle)] text-sm focus:border-drive focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-drive/50" />
            {passphrase.length > 0 && !passphraseValid && (
              <p className="text-[11px] text-warn px-1">Minimum 8 characters required</p>
            )}
          </div>

          <div id="qr-cfg-panel" role="tabpanel" aria-labelledby={tab === 'export' ? 'qr-cfg-tab-export' : 'qr-cfg-tab-import'}>
          {tab === 'export' ? (
            <div className="space-y-2.5 text-center">
              {qrDataUrl && (
                <img
                  src={qrDataUrl}
                  alt="AeroConfig QR"
                  className="mx-auto w-[220px] h-[220px] rounded-xl bg-white p-2"
                />
              )}
              <button
                type="button"
                onClick={() => void handleExportQR()}
                disabled={!passphraseValid || busy}
                className="w-full min-h-[44px] rounded-xl bg-drive text-canvas font-semibold text-sm inline-flex items-center justify-center gap-2 disabled:opacity-40"
              >
                <QrCode className="w-4 h-4" /> Generate Encrypted QR
              </button>
              <button
                type="button"
                onClick={() => void handleDownloadFile()}
                disabled={!passphraseValid || busy}
                className="w-full min-h-[44px] rounded-xl border border-[var(--border-subtle)] bg-elevated text-ink font-medium text-sm inline-flex items-center justify-center gap-2 hover:bg-hover disabled:opacity-40"
              >
                <Download className="w-4 h-4 text-drive" /> Download .aeroconfig File
              </button>
            </div>
          ) : (
            <div className="space-y-3">
              <label
                onClick={() => {
                  markFilePickerOpened();
                  if (pickerFocusRef.current) window.removeEventListener('focus', pickerFocusRef.current);
                  const onFocus = () => { pickerFocusRef.current = null; markFilePickerClosed(); };
                  pickerFocusRef.current = onFocus;
                  window.addEventListener('focus', onFocus, { once: true });
                }}
                className="w-full min-h-[84px] rounded-xl border-2 border-dashed border-[var(--border-strong)] bg-elevated flex flex-col items-center justify-center gap-2 cursor-pointer text-xs text-ink-2 focus-within:ring-2 focus-within:ring-drive"
              >
                <Upload className="w-5 h-5 text-drive" />
                <span>Select .aeroconfig file</span>
                <input type="file" aria-label="Select .aeroconfig backup file" disabled={busy} className="sr-only" onChange={handleImportFile} />
              </label>
              <textarea
                aria-label="Encrypted QR config payload"
                value={pastedPayload}
                onChange={(e) => setPastedPayload(e.target.value)}
                rows={3}
                placeholder="Or paste encrypted QR config payload..."
                className="w-full px-3 py-2 rounded-xl bg-elevated border border-[var(--border-subtle)] text-xs font-mono focus:border-drive focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-drive/50"
              />
              <button type="button" onClick={() => void handleImportPasted()} disabled={busy || !pastedPayload.trim() || !passphrase.trim()} className="w-full min-h-[44px] md:min-h-[38px] rounded-xl bg-drive text-canvas font-semibold text-xs disabled:opacity-40">
                Import Pasted QR Payload
              </button>
            </div>
          )}
          </div>

          {status && <div role="status" aria-live="polite" className="rounded-xl border border-vault/30 bg-[var(--accent-vault-soft)] px-3 py-2 text-xs text-vault text-center font-medium">{status}</div>}
          {error && <p role="alert" className="text-xs text-danger text-center">{error}</p>}
        </div>
      </div>
    </div>
  );
}
