import {
  Archive,
  DatabaseBackup,
  Fingerprint,
  HardDrive,
  Image as ImageIcon,
  Palette,
} from 'lucide-react';
import { useScrollReveal } from '../hooks/useScrollReveal';

const FEATURES = [
  {
    title: 'Seekable Virtual ZIP Folders',
    desc: 'Browse and stream individual files inside 20+ file auto-ZIP archives without downloading the whole archive.',
    icon: Archive,
    accent: 'text-[#0EA5E9]',
  },
  {
    title: 'Rolling .atp Thumbnail Packs',
    desc: 'Fast gallery previews packed into rolling archives synced to #Thumbnails with instant RAM fallback.',
    icon: ImageIcon,
    accent: 'text-indigo-400',
  },
  {
    title: 'Keep-3 Snapshot Auto-Pruning',
    desc: 'Automatic VFS metadata backups in #Normal-VFS-Backups and #Vault-VFS-Backups that automatically prune older snapshots to stay clean.',
    icon: DatabaseBackup,
    accent: 'text-[#06B6D4]',
  },
  {
    title: 'Synced Folder Colors & Mobile Gestures',
    desc: 'Custom folder color tags synced across devices plus mobile long-press multi-select and drag-to-folder drop targets.',
    icon: Palette,
    accent: 'text-amber-400',
  },
  {
    title: 'Linux Native FUSE Mount',
    desc: 'Mount your Telegram Drive directly as a local Linux filesystem for seamless media playback and file browsing.',
    icon: HardDrive,
    accent: 'text-sky-400',
  },
  {
    title: 'BYO Keys & Zero-Knowledge Vault',
    desc: 'AES-256-GCM 64 KB block encryption with Argon2id key derivation, 24-word recovery, and zero third-party backend.',
    icon: Fingerprint,
    accent: 'text-[#10B981]',
  },
];

export function FeatureBento() {
  const ref = useScrollReveal<HTMLElement>();

  const handlePointerMove = (e: React.PointerEvent<HTMLDivElement>) => {
    if (!window.matchMedia('(hover: hover) and (pointer: fine)').matches) return;
    const rect = e.currentTarget.getBoundingClientRect();
    e.currentTarget.style.setProperty('--mx', `${e.clientX - rect.left}px`);
    e.currentTarget.style.setProperty('--my', `${e.clientY - rect.top}px`);
  };

  return (
    <section
      id="features"
      ref={ref}
      className="reveal-section mx-auto max-w-6xl px-4 sm:px-6 py-16 sm:py-20 space-y-10"
    >
      <div className="space-y-3 max-w-2xl">
        <p className="text-xs font-mono font-semibold uppercase tracking-wider text-[#0EA5E9] dark:text-[#06B6D4]">
          Features
        </p>
        <h2 className="text-2xl sm:text-4xl font-extrabold tracking-tight text-slate-900 dark:text-white">
          Engineered for Speed &amp; Privacy
        </h2>
        <p className="text-sm sm:text-base text-slate-600 dark:text-slate-300">
          Every feature is designed to respect your RAM, protect your SSD, and keep your files exclusively yours.
        </p>
      </div>

      <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-5">
        {FEATURES.map((f) => {
          const Icon = f.icon;
          return (
            <div
              key={f.title}
              onPointerMove={handlePointerMove}
              className="spotlight-card rounded-2xl bg-white dark:bg-[#0F172A] border border-slate-200 dark:border-slate-800 p-6 space-y-3 transition-colors hover:border-[#0EA5E9]/40"
            >
              <div className="relative z-10 w-10 h-10 rounded-xl bg-slate-100 dark:bg-[#070B14] border border-slate-200 dark:border-slate-800 flex items-center justify-center">
                <Icon className={`w-5 h-5 ${f.accent}`} />
              </div>
              <h3 className="relative z-10 text-base font-bold text-slate-900 dark:text-white">
                {f.title}
              </h3>
              <p className="relative z-10 text-sm leading-relaxed text-slate-600 dark:text-slate-300">
                {f.desc}
              </p>
            </div>
          );
        })}
      </div>
    </section>
  );
}
