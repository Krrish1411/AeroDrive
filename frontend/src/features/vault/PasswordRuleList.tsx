import { Check, Circle } from 'lucide-react';

export interface PasswordRule {
  label: string;
  ok: boolean;
}

interface PasswordRuleListProps {
  rules: PasswordRule[];
  compact?: boolean;
}

export function PasswordRuleList({ rules, compact = false }: PasswordRuleListProps) {
  const passedCount = rules.filter((r) => r.ok).length;
  const pct = rules.length > 0 ? Math.round((passedCount / rules.length) * 100) : 0;

  return (
    <div className="space-y-2">
      <div
        role="progressbar"
        aria-label="Password strength"
        aria-valuenow={pct}
        aria-valuemin={0}
        aria-valuemax={100}
        className="h-1.5 rounded-full bg-elevated overflow-hidden"
      >
        <div
          style={{ transform: `scaleX(${rules.length > 0 ? passedCount / rules.length : 0})` }}
          className="h-full w-full origin-left bg-vault transition-transform duration-200"
        />
      </div>
      <ul className={compact ? 'flex flex-wrap gap-1.5' : 'space-y-1.5'}>
        {rules.map((r) => (
          <li
            key={r.label}
            className={
              compact
                ? `inline-flex items-center gap-1 px-2 py-0.5 rounded-md text-[11px] font-medium transition-colors duration-150 ${
                    r.ok
                      ? 'bg-[var(--accent-vault-soft)] text-vault border border-[var(--accent-vault-border)]'
                      : 'bg-elevated text-ink-muted border border-[var(--border-subtle)]'
                  }`
                : `text-xs flex items-center gap-2 ${r.ok ? 'text-vault' : 'text-ink-muted'}`
            }
          >
            {r.ok ? (
              <Check aria-hidden="true" className={compact ? 'w-3 h-3 shrink-0' : 'w-3.5 h-3.5 shrink-0'} />
            ) : (
              <Circle aria-hidden="true" className={compact ? 'w-3 h-3 shrink-0' : 'w-3.5 h-3.5 shrink-0'} />
            )}
            <span className="sr-only">{r.ok ? 'Met: ' : 'Not met: '}</span>
            {r.label}
          </li>
        ))}
      </ul>
    </div>
  );
}
