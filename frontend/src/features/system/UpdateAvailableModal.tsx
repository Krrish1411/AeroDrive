import { useEffect, useMemo, useRef, useState } from 'react';
import { useFocusTrap } from '../../hooks/useFocusTrap';
import { Check, Copy, Download, ExternalLink, Sparkles } from 'lucide-react';
import { IconCrossfade } from '../../components/ui/IconCrossfade';
import { openExternalUrl } from '../../lib/externalLink';
import { formatUserError } from '../../lib/formatUserError';
import { useUiStore } from '../../stores/useUiStore';
import type { UpdateCheckDTO } from '../../lib/types';

type NoteBlock =
  | { kind: 'heading'; text: string }
  | { kind: 'bullet'; text: string }
  | { kind: 'text'; text: string };

function cleanInlineMarkdown(s: string): string {
  return s.replace(/\*\*(.*?)\*\*/g, '$1').replace(/`([^`]+)`/g, '$1').trim();
}

const DISTRO_LABEL_RE = /^(Arch Linux\s*\/\s*CachyOS|Debian\s*\/\s*Ubuntu|Fedora\s*\/\s*RHEL|Universal Linux)\b.*:$/i;

function parseReleaseNotes(raw: string, hasTailoredCommand: boolean): NoteBlock[] {
  const lines = raw.split(/\r?\n/);
  const out: NoteBlock[] = [];
  let inCodeFence = false;
  let skippingQuickInstall = false;
  for (const line of lines) {
    const trimmed = line.trim();
    if (trimmed.startsWith('```')) {
      inCodeFence = !inCodeFence;
      continue;
    }
    if (inCodeFence || !trimmed) continue;
    if (/^#{1,6}\s+/.test(trimmed)) {
      const text = cleanInlineMarkdown(trimmed.replace(/^#{1,6}\s+/, ''));
      if (hasTailoredCommand && /quick install|update commands/i.test(text)) {
        skippingQuickInstall = true;
        continue;
      }
      skippingQuickInstall = false;
      if (text) out.push({ kind: 'heading', text });
      continue;
    }
    if (skippingQuickInstall) continue;
    if (hasTailoredCommand && DISTRO_LABEL_RE.test(cleanInlineMarkdown(trimmed))) continue;
    if (/^[-*]\s+/.test(trimmed)) {
      const text = cleanInlineMarkdown(trimmed.replace(/^[-*]\s+/, ''));
      if (text) out.push({ kind: 'bullet', text });
      continue;
    }
    out.push({ kind: 'text', text: cleanInlineMarkdown(trimmed) });
  }
  return out;
}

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
  const dialogRef = useRef<HTMLDivElement | null>(null);
  useFocusTrap(dialogRef, open && Boolean(info));
  const noteBlocks = useMemo(
    () => (info?.release_notes ? parseReleaseNotes(info.release_notes, Boolean(info.update_command)) : []),
    [info?.release_notes, info?.update_command],
  );

  useEffect(() => {
    if (!open) return;
    setCopied(false);
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose();
    };
    const onCloseOverlays = (e: Event) => {
      e.preventDefault();
      onClose();
    };
    window.addEventListener('keydown', onKeyDown);
    window.addEventListener('aerodrive:close-local-overlays', onCloseOverlays);
    return () => {
      window.removeEventListener('keydown', onKeyDown);
      window.removeEventListener('aerodrive:close-local-overlays', onCloseOverlays);
    };
  }, [open, onClose]);

  if (!open || !info) return null;

  const copyCommand = async () => {
    if (!info.update_command) return;
    try {
      await navigator.clipboard.writeText(info.update_command);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 2000);
    } catch (err) {
      setCopied(false);
      useUiStore.getState().showToast(formatUserError(err, 'Could not copy update command'));
    }
  };

  const handleDownloadPackage = async () => {
    if (!info.download_url) return;
    await openExternalUrl(info.download_url);
  };

  return (
    <div
      className="aero-modal-backdrop"
      role="dialog"
      aria-modal="true"
      aria-labelledby="update-modal-title"
      onClick={onClose}
    >
      <div
        ref={dialogRef}
        onClick={(e) => e.stopPropagation()}
        className="aero-modal w-full max-w-lg max-h-[96%] overflow-y-auto overscroll-contain rounded-2xl p-5 bg-surface border border-[var(--border-strong)] shadow-2xl"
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
                className="inline-flex min-h-[44px] sm:min-h-[28px] items-center gap-1 rounded-[6px] border border-[var(--border-subtle)] bg-surface px-2 text-[11px] font-medium text-[var(--text-primary)] hover:bg-[var(--bg-surface-hover)]"
              >
                <IconCrossfade
                  active={copied}
                  className="w-3 h-3"
                  activeIcon={<Check size={12} className="text-[var(--status-sync)]" />}
                  idleIcon={<Copy size={12} />}
                />
                {copied ? 'Copied!' : 'Copy Command'}
              </button>
            </div>
            <pre className="whitespace-pre-wrap break-all max-h-24 overflow-y-auto rounded-lg bg-canvas/80 p-2.5 text-[11px] font-mono leading-relaxed text-[var(--text-primary)] border border-[var(--border-subtle)]">
              {info.update_command}
            </pre>
          </div>
        )}

        {noteBlocks.length > 0 && (
          <div className="mt-3 max-h-36 space-y-1.5 overflow-y-auto rounded-[10px] border border-[var(--border-subtle)] bg-elevated p-3 text-xs text-[var(--text-muted)]">
            {noteBlocks.map((block, idx) => {
              if (block.kind === 'heading') {
                return (
                  <p key={idx} className="pt-1 font-semibold text-[var(--text-primary)] first:pt-0">
                    {block.text}
                  </p>
                );
              }
              if (block.kind === 'bullet') {
                return (
                  <div key={idx} className="flex items-start gap-2">
                    <span className="mt-1.5 h-1 w-1 shrink-0 rounded-full bg-[var(--accent-drive)]" />
                    <span>{block.text}</span>
                  </div>
                );
              }
              return <p key={idx}>{block.text}</p>;
            })}
          </div>
        )}

        <div className="mt-4 flex flex-wrap items-center justify-between gap-2 pt-3 border-t border-[var(--border-subtle)]">
          <div className="flex flex-wrap items-center gap-2">
            {info.download_url && (
              <button
                type="button"
                onClick={() => void handleDownloadPackage()}
                className="inline-flex min-h-[44px] sm:min-h-[38px] items-center gap-1.5 rounded-[8px] bg-[var(--accent-drive)] px-3 text-xs font-semibold text-canvas"
              >
                <Download size={13} />
                Download Package
              </button>
            )}
            {info.release_url && (
              <button
                type="button"
                onClick={() => void openExternalUrl(info.release_url!)}
                className="inline-flex min-h-[44px] sm:min-h-[38px] items-center gap-1.5 rounded-[8px] border border-[var(--border-subtle)] px-3 text-xs font-medium text-[var(--text-primary)]"
              >
                GitHub
                <ExternalLink size={12} />
              </button>
            )}
          </div>
          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={() => {
                onSkipVersion(info.latest_version);
                onClose();
              }}
              className="min-h-[44px] sm:min-h-[38px] rounded-[8px] px-2 text-[11px] text-[var(--text-muted)] hover:text-[var(--text-primary)]"
            >
              Skip This Version
            </button>
            <button
              type="button"
              onClick={onClose}
              className="min-h-[44px] sm:min-h-[38px] rounded-[8px] border border-[var(--border-subtle)] px-3 text-xs font-medium text-[var(--text-primary)]"
            >
              Remind Later
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}
