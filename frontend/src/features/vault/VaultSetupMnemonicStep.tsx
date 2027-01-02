import { Check, Copy } from 'lucide-react';
import { useUiStore } from '../../stores/useUiStore';

interface VaultSetupMnemonicStepProps {
  words: string[];
  copiedWords: boolean;
  setCopiedWords: (v: boolean) => void;
  clipClearTimerRef: React.MutableRefObject<number | null>;
  onContinue: () => void;
}

export function VaultSetupMnemonicStep({
  words,
  copiedWords,
  setCopiedWords,
  clipClearTimerRef,
  onContinue,
}: VaultSetupMnemonicStepProps) {
  return (
    <>
      <p className="text-xs text-ink-2">
        Write down these 24 words offline. AeroDrive cannot recover your Vault without them.
      </p>
      <div className="grid grid-cols-2 sm:grid-cols-3 gap-2">
        {words.map((w, i) => (
          <div
            key={`${i}-${w}`}
            className="px-2.5 py-2 rounded-lg bg-elevated border border-[var(--border-subtle)] text-xs font-mono tabular-nums"
          >
            <span className="text-ink-muted mr-1.5">{String(i + 1).padStart(2, '0')}</span>
            <span className="text-ink">{w}</span>
          </div>
        ))}
      </div>
      <div className="flex justify-end">
        <button
          type="button"
          onClick={() => {
            void navigator.clipboard
              ?.writeText(words.join(' '))
              .then(() => {
                setCopiedWords(true);
                window.setTimeout(() => setCopiedWords(false), 2000);
                if (clipClearTimerRef.current !== null) window.clearTimeout(clipClearTimerRef.current);
                clipClearTimerRef.current = window.setTimeout(() => {
                  clipClearTimerRef.current = null;
                  void navigator.clipboard?.writeText('').catch(() => undefined);
                }, 60_000);
              })
              .catch(() => useUiStore.getState().showToast('Copy failed'));
          }}
          className="min-h-[44px] sm:min-h-[36px] px-3 rounded-lg bg-elevated hover:bg-hover border border-[var(--border-subtle)] text-xs font-medium text-ink inline-flex items-center gap-1.5"
        >
          {copiedWords ? <Check className="w-3.5 h-3.5 text-vault" /> : <Copy className="w-3.5 h-3.5 text-vault" />}
          <span role="status" aria-live="polite">{copiedWords ? 'Copied' : 'Copy 24 Words'}</span>
        </button>
      </div>
      <button
        type="button"
        onClick={onContinue}
        className="w-full min-h-[48px] rounded-xl bg-vault text-canvas font-semibold text-sm"
      >
        I Saved All 24 Words — Verify
      </button>
    </>
  );
}
