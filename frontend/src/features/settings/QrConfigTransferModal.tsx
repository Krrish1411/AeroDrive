import { useState } from 'react';
import QRCode from 'qrcode';
import { Download, QrCode, Upload, X } from 'lucide-react';
import { apiRequest } from '../../lib/api';
import { useVaultStore } from '../../stores/useVaultStore';

interface QrConfigTransferModalProps {
  onClose: () => void;
}

export default function QrConfigTransferModal({ onClose }: QrConfigTransferModalProps) {
  const [tab, setTab] = useState<'export' | 'import'>('export');
  const [passphrase, setPassphrase] = useState('');
  const [qrDataUrl, setQrDataUrl] = useState<string | null>(null);
  const [status, setStatus] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const markFilePickerOpened = useVaultStore((s) => s.markFilePickerOpened);
  const markFilePickerClosed = useVaultStore((s) => s.markFilePickerClosed);

  const handleExportQR = async () => {
    setError(null);
    setStatus(null);
    try {
      const res = await apiRequest<{ qr_chunks: string[] }>('/api/v1/config/export', {
        method: 'POST',
        body: JSON.stringify({
          passphrase,
          include_bots: true,
          include_api_creds: true,
          format: 'qr',
        }),
      });
      if (res.qr_chunks?.[0]) {
        setQrDataUrl(await QRCode.toDataURL(res.qr_chunks[0], { width: 220, margin: 1 }));
        setStatus('Local-only config QR generated (sessions strictly excluded).');
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Export failed');
    }
  };

  const handleImportFile = async (e: React.ChangeEvent<HTMLInputElement>) => {
    markFilePickerClosed();
    const file = e.target.files?.[0];
    if (!file) return;
    if (!file.name.toLowerCase().endsWith('.aeroconfig')) {
      setError('Please select a valid .aeroconfig file.');
      return;
    }
    try {
      const buf = new Uint8Array(await file.arrayBuffer());
      let bin = '';
      for (const byte of buf) bin += String.fromCharCode(byte);
      await apiRequest('/api/v1/config/import', {
        method: 'POST',
        body: JSON.stringify({ passphrase, payload_b64: btoa(bin) }),
      });
      setStatus('Imported local bot tokens & settings successfully.');
      setError(null);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Import failed');
    }
  };

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-3">
      <div className="aero-glass rounded-2xl w-full max-w-md max-h-[96%] overflow-y-auto aero-enter">
        <div className="aero-modal-header flex items-center justify-between px-5 py-4 border-b border-[var(--border-subtle)]">
          <div className="flex items-center gap-2">
            <QrCode className="w-5 h-5 text-drive" />
            <h2 className="text-base font-semibold">Transfer Bots &amp; Config</h2>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="Close"
            className="min-h-[40px] min-w-[40px] rounded-lg hover:bg-hover inline-flex items-center justify-center text-ink-2"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        <div className="p-5 space-y-4">
          <div className="grid grid-cols-2 gap-1 p-1 rounded-xl bg-elevated">
            <button
              type="button"
              onClick={() => setTab('export')}
              className={`min-h-[38px] rounded-lg text-xs font-medium ${
                tab === 'export' ? 'bg-[var(--accent-drive-soft)] text-drive' : 'text-ink-2'
              }`}
            >
              Export Local
            </button>
            <button
              type="button"
              onClick={() => setTab('import')}
              className={`min-h-[38px] rounded-lg text-xs font-medium ${
                tab === 'import' ? 'bg-[var(--accent-drive-soft)] text-drive' : 'text-ink-2'
              }`}
            >
              Import .aeroconfig
            </button>
          </div>

          <input
            type="password"
            value={passphrase}
            onChange={(e) => setPassphrase(e.target.value)}
            placeholder="Temporary transfer passphrase"
            className="w-full min-h-[46px] px-3.5 rounded-xl bg-elevated border border-[var(--border-subtle)] text-sm focus:outline-none focus:border-drive"
          />

          {tab === 'export' ? (
            <div className="space-y-3 text-center">
              {qrDataUrl && (
                <img
                  src={qrDataUrl}
                  alt="AeroConfig QR"
                  className="mx-auto w-[220px] h-[220px] rounded-xl bg-white p-2"
                />
              )}
              <button
                type="button"
                onClick={handleExportQR}
                disabled={!passphrase}
                className="w-full min-h-[46px] rounded-xl bg-drive text-canvas font-semibold text-sm inline-flex items-center justify-center gap-2 disabled:opacity-40"
              >
                <Download className="w-4 h-4" /> Generate Encrypted QR
              </button>
            </div>
          ) : (
            <label
              onClick={() => {
                markFilePickerOpened();
                window.addEventListener('focus', () => markFilePickerClosed(), { once: true });
              }}
              className="w-full min-h-[96px] rounded-xl border-2 border-dashed border-[var(--border-strong)] bg-elevated flex flex-col items-center justify-center gap-2 cursor-pointer text-xs text-ink-2"
            >
              <Upload className="w-5 h-5 text-drive" />
              <span>Select .aeroconfig file</span>
              <input
                type="file"
                accept="*/*"
                className="hidden"
                onChange={handleImportFile}
              />
            </label>
          )}

          {status && <p className="text-xs text-vault text-center">{status}</p>}
          {error && <p className="text-xs text-danger text-center">{error}</p>}
        </div>
      </div>
    </div>
  );
}
