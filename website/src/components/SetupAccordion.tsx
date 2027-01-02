import { useState } from 'react';
import { ChevronDown } from 'lucide-react';
import { useScrollReveal } from '../hooks/useScrollReveal';

const STEPS = [
  {
    id: 'step-1',
    title: 'Step 1 — Get Your Own Telegram API Credentials (my.telegram.org)',
    body: 'Create your personal API_ID and API_HASH in 60 seconds at my.telegram.org so you never depend on shared third-party keys. Your credentials stay encrypted locally on your device.',
  },
  {
    id: 'step-2',
    title: 'Step 2 — Sign In with QR Code or Phone OTP + 2FA',
    body: 'Authenticate directly over official Telegram MTProto with full 2FA password support. AeroDrive never uses middleman servers or stores your password.',
  },
  {
    id: 'step-3',
    title: 'Step 3 — Automatic 6-Topic Supergroup Provisioning',
    body: 'AeroDrive automatically creates and links your private supergroup with #Normal-Drive, #Encrypted-Vault, #Normal-VFS-Backups, #Vault-VFS-Backups, #Thumbnails, and #Vault-Thumbnails.',
  },
];

export function SetupAccordion() {
  const ref = useScrollReveal<HTMLElement>();
  const [openId, setOpenId] = useState<string>('step-1');

  return (
    <section
      id="setup"
      ref={ref}
      className="reveal-section mx-auto max-w-4xl px-4 sm:px-6 py-16 sm:py-20 space-y-8"
    >
      <div className="space-y-2 text-center">
        <p className="text-xs font-mono font-semibold uppercase tracking-wider text-[#0EA5E9] dark:text-[#06B6D4]">
          Quick Start
        </p>
        <h2 className="text-2xl sm:text-4xl font-extrabold tracking-tight text-slate-900 dark:text-white">
          Up and Running in 3 Steps
        </h2>
      </div>

      <div className="space-y-3">
        {STEPS.map((step) => {
          const isOpen = openId === step.id;
          const btnId = `${step.id}-trigger`;
          const panelId = `${step.id}-panel`;
          return (
            <div
              key={step.id}
              className="rounded-2xl bg-white dark:bg-[#0F172A] border border-slate-200 dark:border-slate-800 overflow-hidden"
            >
              <button
                id={btnId}
                type="button"
                aria-expanded={isOpen}
                aria-controls={panelId}
                onClick={() => setOpenId(isOpen ? '' : step.id)}
                className="w-full min-h-[56px] px-5 py-4 flex items-center justify-between gap-3 text-left cursor-pointer"
              >
                <span className="text-sm sm:text-base font-semibold text-slate-900 dark:text-white">
                  {step.title}
                </span>
                <ChevronDown
                  className={`w-4 h-4 text-slate-500 shrink-0 transition-transform duration-200 ${
                    isOpen ? 'rotate-180 text-[#0369a1] dark:text-[#38bdf8]' : ''
                  }`}
                />
              </button>
              <div
                id={panelId}
                role="region"
                aria-labelledby={btnId}
                aria-hidden={!isOpen}
                inert={!isOpen || undefined}
                className="accordion-grid"
                data-open={isOpen ? 'true' : 'false'}
              >
                <div className="accordion-inner">
                  <p className="px-5 pb-5 text-sm leading-relaxed text-slate-600 dark:text-slate-300">
                    {step.body}
                  </p>
                </div>
              </div>
            </div>
          );
        })}
      </div>
    </section>
  );
}
