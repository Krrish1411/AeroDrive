import { Capacitor, registerPlugin } from '@capacitor/core';

interface SafExportPlugin {
  saveBytesToDownloads?: (opts: {
    base64Data: string;
    fileName: string;
    mimeType: string;
  }) => Promise<{ file_name?: string }>;
}

const SafTransfer = registerPlugin<SafExportPlugin>('SafTransfer');

export function isAeroConfigFileName(name: string): boolean {
  return /\.aeroconfig(\s*\(\d+\))?$/i.test(name.trim());
}

export async function saveAeroConfigBytes(b64: string, fileName: string): Promise<string> {
  if (Capacitor.isNativePlatform() && Capacitor.getPlatform() === 'android') {
    if (typeof SafTransfer.saveBytesToDownloads === 'function') {
      const res = await SafTransfer.saveBytesToDownloads({
        base64Data: b64,
        fileName,
        mimeType: 'application/octet-stream',
      });
      return `Saved config to Downloads/${res.file_name || fileName}`;
    }
    throw new Error('Native Downloads export unavailable — use QR Code or copy config text instead.');
  }
  const bin = atob(b64);
  const bytes = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
  const blob = new Blob([bytes], { type: 'application/octet-stream' });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = fileName;
  document.body.appendChild(a);
  a.click();
  a.remove();
  window.setTimeout(() => URL.revokeObjectURL(url), 10000);
  return `Downloaded ${fileName} to your Downloads folder`;
}
