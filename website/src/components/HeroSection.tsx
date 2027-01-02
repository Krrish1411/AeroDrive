import { useRef, useState } from 'react';
import {
  Archive,
  Database,
  Download,
  FileText,
  Folder,
  Github,
  Image as ImageIcon,
  Lock,
  ShieldCheck,
} from 'lucide-react';
import type { ParsedRelease, VisitorOS } from '../hooks/useGitHubRelease';

interface HeroSectionProps {
  release: ParsedRelease;
}

const TOPICS = [
  {
    id: 'normal',
    label: '#Normal-Drive',
    badge: 'normal_vfs.db',
    color: 'text-[#0369A1] dark:text-[#0EA5E9]',
    dot: 'bg-[#0EA5E9]',
    files: [
      { name: 'Project-Assets.zip', meta: 'Virtual ZIP • 142 MB', icon: Archive },
      { name: 'Trip-2026/', meta: 'Folder • 64 items', icon: Folder },
      { name: 'Roadmap.pdf', meta: 'Document • 3.8 MB', icon: FileText },
    ],
  },
  {
    id: 'vault',
    label: '#Encrypted-Vault',
    badge: 'AES-256-GCM',
    color: 'text-[#047857] dark:text-[#10B981]',
    dot: 'bg-[#10B981]',
    files: [
      { name: 'vault_vfs.db', meta: 'RAM-Only • Wiped on lock', icon: Lock },
      { name: 'identity-docs.vault', meta: 'Zero-Knowledge • 64 KB blocks', icon: ShieldCheck },
      { name: 'recovery-check.ok', meta: 'AES-256-GCM', icon: Lock },
    ],
  },
  {
    id: 'vfs',
    label: '#Normal-VFS-Backups',
    badge: 'Keep-3 Auto-Prune',
    color: 'text-[#0E7490] dark:text-[#06B6D4]',
    dot: 'bg-[#06B6D4]',
    files: [
      { name: 'normal_vfs.db.zst', meta: 'Latest snapshot • Synced', icon: Database },
      { name: 'normal_vfs_prev.db.zst', meta: 'Backup #2 • WAL flushed', icon: Database },
      { name: 'normal_vfs_old.db.zst', meta: 'Backup #3 • Auto-pruned', icon: Database },
    ],
  },
  {
    id: 'thumbs',
    label: '#Thumbnails',
    badge: 'Rolling .atp',
    color: 'text-indigo-700 dark:text-indigo-400',
    dot: 'bg-indigo-400',
    files: [
      { name: 'thumb_pack_normal.atp', meta: 'Active • 18 / 80 items', icon: ImageIcon },
      { name: 'thumb_pack_01.atp', meta: 'Frozen • 840 KB WebP', icon: ImageIcon },
      { name: 'ram-fallback.cache', meta: 'Instant preview ready', icon: ImageIcon },
    ],
  },
] as const;

const OS_LABELS: Record<VisitorOS, string> = {
  linux: 'Download for Linux',
  windows: 'Download for Windows',
  android: 'Download for Android',
};

export function HeroSection({ release }: HeroSectionProps) {
  const [activeTopic, setActiveTopic] = useState<string>(TOPICS[0].id);
  const ctaRef = useRef<HTMLAnchorElement | null>(null);
  const selected = TOPICS.find((t) => t.id === activeTopic) ?? TOPICS[0];

  const handleMagneticMove = (e: React.PointerEvent<HTMLAnchorElement>) => {
    if (!window.matchMedia('(hover: hover) and (pointer: fine)').matches) return;
    if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) return;
    const el = ctaRef.current;
    if (!el) return;
    const rect = el.getBoundingClientRect();
    const dx = Math.max(-4, Math.min(4, ((e.clientX - (rect.left + rect.width / 2)) / rect.width) * 8));
    const dy = Math.max(-4, Math.min(4, ((e.clientY - (rect.top + rect.height / 2)) / rect.height) * 8));
    el.style.transform = `translate3d(${dx}px, ${dy}px, 0)`;
  };

  const handleMagneticLeave = () => {
    if (ctaRef.current) ctaRef.current.style.transform = 'translate3d(0, 0, 0)';
  };

  return (
    <section className="relative overflow-hidden pt-10 pb-16 sm:pt-16 sm:pb-24">
      <div
        aria-hidden="true"
        className="aurora-orb pointer-events-none absolute -top-24 -left-24 w-72 h-72 sm:w-96 sm:h-96 rounded-full bg-[#0EA5E9]/20 blur-3xl"
      />
      <div
        aria-hidden="true"
        className="aurora-orb-delay pointer-events-none absolute top-20 -right-24 w-72 h-72 sm:w-96 sm:h-96 rounded-full bg-[#06B6D4]/20 blur-3xl"
      />

      <div className="relative mx-auto max-w-6xl px-4 sm:px-6 grid lg:grid-cols-12 gap-10 lg:gap-12 items-center">
        <div className="lg:col-span-6 space-y-6 hero-rise">
          <a
            href={release.htmlUrl}
            target="_blank"
            rel="noreferrer"
            className="inline-flex items-center gap-2 min-h-[44px] sm:min-h-0 px-3 py-1.5 rounded-full bg-slate-100 dark:bg-[#0F172A] border border-slate-200 dark:border-slate-800 text-xs font-medium text-slate-700 dark:text-slate-200 hover:border-[#0EA5E9]/60 transition-colors"
          >
            <span className="w-2 h-2 rounded-full bg-[#06B6D4]" />
            <span className="font-mono font-semibold text-[#0369a1] dark:text-[#38bdf8]">
              {release.tag}
            </span>
            <span aria-hidden="true" className="text-slate-500 dark:text-slate-400">•</span>
            <span>{release.isPrerelease ? 'Pre-release' : 'Latest Release'}</span>
          </a>

          <h1 className="text-3xl sm:text-5xl font-extrabold tracking-tight leading-[1.08] text-slate-900 dark:text-white">
            Unlimited Cloud Drive.
            <br />
            <span className="bg-gradient-to-r from-[#0EA5E9] to-[#06B6D4] bg-clip-text text-transparent">
              Powered by Your Telegram.
            </span>
          </h1>

          <p className="text-base sm:text-lg text-slate-600 dark:text-slate-300 leading-relaxed max-w-xl">
            Zero-SSD-wear RAM streaming, dual-database isolation, and a zero-knowledge Encrypted
            Vault — built with Go, React, and your own Telegram supergroup.
          </p>

          <div className="flex flex-wrap items-center gap-3 pt-1">
            <a
              ref={ctaRef}
              href="#download"
              onPointerMove={handleMagneticMove}
              onPointerLeave={handleMagneticLeave}
              className="min-h-[48px] px-6 rounded-xl bg-gradient-to-r from-[#0369A1] to-[#0E7490] text-white text-sm font-semibold inline-flex items-center justify-center gap-2 shadow-lg shadow-[#0369A1]/25 active:scale-[0.97] transition-transform"
            >
              <Download className="w-4 h-4" />
              {OS_LABELS[release.detectedOS]}
            </a>
            <a
              href="https://github.com/krrish1411/AeroDrive"
              target="_blank"
              rel="noreferrer"
              className="min-h-[48px] px-5 rounded-xl bg-white dark:bg-[#0F172A] border border-slate-300 dark:border-slate-700 text-slate-800 dark:text-slate-100 text-sm font-semibold inline-flex items-center justify-center gap-2 hover:border-[#0EA5E9]/60 active:scale-[0.97] transition-[transform,border-color] duration-150"
            >
              <Github className="w-4 h-4" />
              View on GitHub
            </a>
          </div>
        </div>

        <div className="lg:col-span-6">
          <div className="rounded-2xl bg-white/90 dark:bg-[#0F172A]/90 border border-slate-200 dark:border-slate-800 shadow-2xl overflow-hidden backdrop-blur-sm">
            <div className="flex flex-wrap items-center justify-between gap-2 px-4 py-3 border-b border-slate-200 dark:border-slate-800 bg-slate-50/80 dark:bg-[#070B14]/70">
              <div className="flex items-center gap-1.5">
                <span className="w-2.5 h-2.5 rounded-full bg-rose-400/80" />
                <span className="w-2.5 h-2.5 rounded-full bg-amber-400/80" />
                <span className="w-2.5 h-2.5 rounded-full bg-emerald-400/80" />
              </div>
              <div className="flex items-center gap-2 text-[11px] font-mono text-slate-500 dark:text-slate-400">
                <span>RAM: 512 KB Ring</span>
                <span>•</span>
                <span className="text-[#047857] dark:text-[#10B981]">SSD: 0 B</span>
                <span className="hidden sm:inline">• MTProto</span>
              </div>
            </div>

            <div className="grid sm:grid-cols-12 min-h-[260px]">
              <div className="sm:col-span-5 border-b sm:border-b-0 sm:border-r border-slate-200 dark:border-slate-800 p-2.5 space-y-1">
                {TOPICS.map((t) => {
                  const active = t.id === activeTopic;
                  return (
                    <button
                      key={t.id}
                      type="button"
                      onClick={() => setActiveTopic(t.id)}
                      className={`w-full min-h-[44px] px-3 rounded-xl text-left flex items-center gap-2.5 transition-colors cursor-pointer ${
                        active
                          ? 'bg-[#0EA5E9]/10 dark:bg-[#0EA5E9]/15 border border-[#0EA5E9]/30'
                          : 'border border-transparent hover:bg-slate-100 dark:hover:bg-slate-800/60'
                      }`}
                    >
                      <span className={`w-2 h-2 rounded-full shrink-0 ${t.dot}`} />
                      <span className="text-xs font-mono font-semibold truncate text-slate-800 dark:text-slate-100">
                        {t.label}
                      </span>
                    </button>
                  );
                })}
              </div>

              <div className="sm:col-span-7 p-4 space-y-3">
                <div className="flex items-center justify-between gap-2">
                  <span className={`text-xs font-mono font-semibold ${selected.color}`}>
                    {selected.label}
                  </span>
                  <span className="text-[10px] font-mono px-2 py-0.5 rounded-full bg-slate-100 dark:bg-slate-800 text-slate-600 dark:text-slate-300">
                    {selected.badge}
                  </span>
                </div>

                <div className="space-y-2">
                  {selected.files.map((file) => {
                    const Icon = file.icon;
                    return (
                      <div
                        key={file.name}
                        className="p-2.5 rounded-xl bg-slate-50 dark:bg-[#070B14]/70 border border-slate-200/80 dark:border-slate-800/80 flex items-center gap-3"
                      >
                        <div className="w-8 h-8 rounded-lg bg-white dark:bg-[#0F172A] border border-slate-200 dark:border-slate-700 flex items-center justify-center shrink-0">
                          <Icon className={`w-4 h-4 ${selected.color}`} />
                        </div>
                        <div className="min-w-0">
                          <p className="text-xs font-medium truncate text-slate-800 dark:text-slate-100">
                            {file.name}
                          </p>
                          <p className="text-[11px] font-mono text-slate-500 dark:text-slate-400">
                            {file.meta}
                          </p>
                        </div>
                      </div>
                    );
                  })}
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>
    </section>
  );
}
