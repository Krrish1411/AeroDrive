import { useEffect, useState } from 'react';
import { Check, Copy, Download, ExternalLink, Sparkles } from 'lucide-react';
import type { UpdateCheckDTO } from '../../lib/types';

interface UpdateAvailableModalProps {
  open: boolean;
  info: UpdateCheckDTO | null;
  onClose: () => void;
  onSkipVersion: (version: string) => void;
}

export function UpdateAvailableModal({
  open,
  info,
  onClose,
  onSkipVersion,
}: UpdateAvailableModalProps) {
  const [copied, setCopied] = useState(false);

  useEffect(() => {
    if (!open) return;
    setCopied(false);
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose();
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [open, onClose]);

  if (!open || !info) return null;

  const copyCommand = async () => {
    if (!info.update_command) return;
    try {
      await navigator.clipboard.writeText(info.update_command);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 2000);
    } catch {
      setCopied(false);
    }
  };

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-4"
      role="dialog"
      aria-modal="true"
      aria-labelledby="update-modal-title"
      onClick={onClose}
    >
      <div
        onClick={(e) => e.stopPropagation()}
        className="w-full max-w-md rounded-[14px] border border-[var(--border-subtle)] bg-surface p-5 shadow-xl"
      >
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <Sparkles size={16} className="text-[var(--accent-drive)]" />
            <h2 id="update-modal-title" className="text-sm font-semibold text-[var(--text-primary)]">
              Update Available
            </h2>
          </div>
          <div className="flex flex-wrap items-center gap-1.5">
            <span className="rounded-full bg-[var(--accent-drive-soft)] px-2.5 py-0.5 text-[11px] font-medium text-[var(--accent-drive)] tabular-nums">
              v{info.current_version} → v{info.latest_version}
            </span>
            {info.is_prerelease && (
              <span className="rounded-full border border-[var(--status-warn)] px-2 py-0.5 text-[10px] font-medium text-[var(--status-warn)]">
                Pre-release
              </span>
            )}
          </div>
        </div>

        <p className="mt-2 text-xs text-[var(--text-muted)]">
          Detected: <span className="text-[var(--text-primary)]">{info.package_label}</span>
        </p>

        {info.update_command && (
          <div className="mt-3 rounded-[10px] border border-[var(--border-subtle)] bg-elevated p-3">
            <div className="mb-1.5 flex items-center justify-between gap-2">
              <span className="text-[11px] font-medium text-[var(--text-muted)]">
                One-command update
              </span>
              <button
                type="button"
                onClick={() => void copyCommand()}
                className="inline-flex min-h-[28px] items-center gap-1 rounded-[6px] border border-[var(--border-subtle)] bg-surface px-2 text-[11px] font-medium text-[var(--text-primary)] hover:bg-[var(--bg-surface-hover)]"
              >
                {copied ? <Check size={12} className="text-[var(--status-sync)]" /> : <Copy size={12} />}
                {copied ? 'Copied!' : 'Copy Command'}
              </button>
            </div>
            <pre className="overflow-x-auto font-mono text-[11px] leading-relaxed text-[var(--text-primary)]">
              {info.update_command}
            </pre>
          </div>
        )}

        {info.release_notes && (
          <div className="mt-3 max-h-36 overflow-y-auto rounded-[10px] border border-[var(--border-subtle)] bg-elevated p-3 text-xs whitespace-pre-wrap text-[var(--text-muted)]">
            {info.release_notes}
          </div>
        )}

        <div className="mt-4 flex flex-wrap items-center justify-between gap-2">
          <div className="flex flex-wrap items-center gap-2">
            {info.download_url && (
              <a
                href={info.download_url}
                target="_blank"
                rel="noreferrer"
                className="inline-flex min-h-[38px] items-center gap-1.5 rounded-[8px] bg-[var(--accent-drive)] px-3 text-xs font-semibold text-canvas"
              >
                <Download size={13} />
                Download Package
              </a>
            )}
            {info.release_url && (
              <a
                href={info.release_url}
                target="_blank"
                rel="noreferrer"
                className="inline-flex min-h-[38px] items-center gap-1.5 rounded-[8px] border border-[var(--border-subtle)] px-3 text-xs font-medium text-[var(--text-primary)]"
              >
                GitHub
                <ExternalLink size={12} />
              </a>
            )}
          </div>
          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={() => {
                onSkipVersion(info.latest_version);
                onClose();
              }}
              className="min-h-[38px] rounded-[8px] px-2 text-[11px] text-[var(--text-muted)] hover:text-[var(--text-primary)]"
            >
              Skip This Version
            </button>
            <button
              type="button"
              onClick={onClose}
              className="min-h-[38px] rounded-[8px] border border-[var(--border-subtle)] px-3 text-xs font-medium text-[var(--text-primary)]"
            >
              Remind Later
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}
