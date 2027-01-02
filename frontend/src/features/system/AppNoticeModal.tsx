import { useFocusTrap } from '../../hooks/useFocusTrap';
import { useAnimatedPresence } from '../../hooks/useAnimatedPresence';
import { useCallback, useRef, useEffect } from 'react';
import { HardDrive, KeyRound, Lock, RefreshCw } from 'lucide-react';
import { APP_VERSION } from '../../lib/version';

interface AppNoticeModalProps {
  open: boolean;
  onClose: () => void;
}

const NOTICE_ITEMS = [
  {
    icon: HardDrive,
    title: 'RAM-First Zero-SSD-Wear',
    body: 'RAM-first streaming (bounded 0600 temp files used only for Normal Drive ZIP/thumbnail fallback and atomic downloads; zero plaintext Vault disk writes).',
  },
  {
    icon: KeyRound,
    title: 'Your Own Telegram Credentials',
    body: 'AeroDrive ships with zero hardcoded API keys; credentials stay sealed locally on your device.',
  },
  {
    icon: Lock,
    title: 'Normal Drive vs. Encrypted Vault',
    body: 'Normal Drive stores files in your private Telegram channel with a readable index. Use Encrypted Vault (AES-256-GCM + 24-word recovery phrase) for private files.',
  },
  {
    icon: RefreshCw,
    title: 'Smart Native Updates',
    body: 'On Linux, AeroDrive detects your package format (Arch/CachyOS, Debian, Fedora, or AppImage) and provides tailored 1-click update commands in Settings.',
  },
];

export function AppNoticeModal({ open, onClose }: AppNoticeModalProps) {
  const dialogRef = useRef<HTMLDivElement | null>(null);
  useFocusTrap(dialogRef, open);
  const { rendered, exiting } = useAnimatedPresence(open);
  const dismiss = useCallback(() => {
    try {
      localStorage.setItem('aerodrive_seen_notice_version', APP_VERSION);
    } catch {
      // Storage unavailable.
    }
    onClose();
  }, [onClose]);

  useEffect(() => {
    if (!open) return;
    const onKeyDown = (e: KeyboardEvent) => { if (e.key === 'Escape') dismiss(); };
    const onBack = (e: Event) => { e.preventDefault(); dismiss(); };
    window.addEventListener('keydown', onKeyDown);
    window.addEventListener('aerodrive:close-local-overlays', onBack);
    return () => { window.removeEventListener('keydown', onKeyDown); window.removeEventListener('aerodrive:close-local-overlays', onBack); };
  }, [open, dismiss]);

  if (!rendered) return null;

  const isBeta = /-rc|-beta|-alpha/i.test(APP_VERSION);

  return (
    <div
      className={`aero-modal-backdrop ${exiting ? 'aero-backdrop-exit pointer-events-none' : ''}`}
      role="dialog"
      aria-modal="true"
      aria-labelledby="app-notice-title"
      onClick={dismiss}
    >
      <div
        onClick={(e) => e.stopPropagation()}
        ref={dialogRef} className={`aero-modal w-full max-w-md max-h-[96%] overflow-y-auto overscroll-contain rounded-[14px] p-5 ${exiting ? 'aero-exit pointer-events-none' : 'aero-modal-pop'}`}
      >
        <div className="flex flex-wrap items-center gap-2">
          <h2 id="app-notice-title" className="text-sm font-semibold text-[var(--text-primary)]">
            Welcome to AeroDrive v{APP_VERSION}
          </h2>
          {isBeta && (
            <span className="rounded-full border border-[var(--status-warn)] px-2 py-0.5 text-[10px] font-medium text-[var(--status-warn)]">
              Beta / Release Candidate
            </span>
          )}
        </div>

        <ul className="mt-4 space-y-3">
          {NOTICE_ITEMS.map(({ icon: Icon, title, body }) => (
            <li key={title} className="flex items-start gap-2.5">
              <span className="mt-0.5 rounded-[8px] bg-[var(--accent-drive-soft)] p-1.5 text-[var(--accent-drive)]">
                <Icon size={14} />
              </span>
              <div className="min-w-0">
                <p className="text-xs font-semibold text-[var(--text-primary)]">{title}</p>
                <p className="mt-0.5 text-xs leading-relaxed text-[var(--text-muted)]">{body}</p>
              </div>
            </li>
          ))}
        </ul>

        <div className="mt-5 flex justify-end">
          <button
            type="button"
            onClick={dismiss}
            className="min-h-[44px] sm:min-h-[40px] rounded-[8px] bg-[var(--accent-drive)] px-4 text-xs font-semibold text-canvas"
          >
            Got it, Continue
          </button>
        </div>
      </div>
    </div>
  );
}
