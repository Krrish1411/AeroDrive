import { useState } from 'react';
import { Check, Copy, Download, ExternalLink, ShieldCheck, Smartphone } from 'lucide-react';
import type { ParsedRelease, ReleaseAsset, VisitorOS } from '../hooks/useGitHubRelease';
import { useScrollReveal } from '../hooks/useScrollReveal';
import { useSlidingPill } from '../hooks/useSlidingPill';

interface DownloadHubProps {
  release: ParsedRelease;
}

function formatSize(bytes: number): string {
  if (!bytes || bytes <= 0) return '';
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

export function DownloadHub({ release }: DownloadHubProps) {
  const ref = useScrollReveal<HTMLElement>();
  const [os, setOs] = useState<VisitorOS>(release.detectedOS);
  const [copiedKey, setCopiedKey] = useState<string | null>(null);
  const [copyStatus, setCopyStatus] = useState<string>('');
  const { containerRef, registerItem, pillStyle } = useSlidingPill(os);

  const copyCmd = async (key: string, cmd: string) => {
    try {
      await navigator.clipboard.writeText(cmd);
      setCopiedKey(key);
      setCopyStatus('Install command copied to clipboard.');
      window.setTimeout(() => {
        setCopiedKey((prev) => (prev === key ? null : prev));
        setCopyStatus('');
      }, 2000);
    } catch {
      setCopyStatus('Copy failed — please select and copy the command manually.');
    }
  };

  const ver = release.tag.replace(/^v/, '');
  const linuxCards: {
    key: string;
    title: string;
    subtitle: string;
    caption: string;
    asset: ReleaseAsset | null;
    command: string;
  }[] = [
    {
      key: 'arch',
      title: 'Arch / CachyOS',
      subtitle: '.pkg.tar.zst package',
      caption: 'After downloading, install locally:',
      asset: release.linux.arch,
      command: `sudo pacman -U ~/Downloads/${release.linux.arch?.name || `AeroDrive-${ver}-linux-amd64.pkg.tar.zst`}`,
    },
    {
      key: 'deb',
      title: 'Debian / Ubuntu',
      subtitle: '.deb package',
      caption: 'After downloading, install locally:',
      asset: release.linux.deb,
      command: `sudo apt install ~/Downloads/${release.linux.deb?.name || `AeroDrive-${ver}-linux-amd64.deb`}`,
    },
    {
      key: 'rpm',
      title: 'Fedora / RHEL',
      subtitle: '.rpm package',
      caption: 'After downloading, install locally:',
      asset: release.linux.rpm,
      command: `sudo dnf install ~/Downloads/${release.linux.rpm?.name || `AeroDrive-${ver}-linux-amd64.rpm`}`,
    },
    {
      key: 'appimage',
      title: 'Universal AppImage',
      subtitle: 'Portable fallback',
      caption: 'After downloading, make executable:',
      asset: release.linux.appImage,
      command: `chmod +x ~/Downloads/${release.linux.appImage?.name || `AeroDrive-${ver}-linux-amd64.AppImage`}`,
    },
  ];

  const renderAssetLink = (asset: ReleaseAsset | null, label: string) => {
    const href = asset?.url || release.htmlUrl;
    const isFallback = !asset?.url;
    return (
      <a
        href={href}
        target="_blank"
        rel="noreferrer"
        className="min-h-[44px] px-4 rounded-xl bg-gradient-to-r from-[#0369A1] to-[#0E7490] text-white text-xs font-semibold inline-flex items-center justify-center gap-2 active:scale-[0.97] transition-transform"
      >
        {isFallback ? <ExternalLink className="w-3.5 h-3.5" /> : <Download className="w-3.5 h-3.5" />}
        {isFallback ? 'View on GitHub Releases' : label}
      </a>
    );
  };

  return (
    <section
      id="download"
      ref={ref}
      className="reveal-section mx-auto max-w-6xl px-4 sm:px-6 py-16 sm:py-20 space-y-8"
    >
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div className="space-y-2">
          <p className="text-xs font-mono font-semibold uppercase tracking-wider text-[#0369A1] dark:text-[#06B6D4]">
            Download
          </p>
          <h2 className="text-2xl sm:text-4xl font-extrabold tracking-tight text-slate-900 dark:text-white">
            Get AeroDrive <span className="font-mono text-[#0369A1] dark:text-[#06B6D4]">{release.tag}</span>
          </h2>
          <div className="flex flex-wrap items-center gap-3 text-xs text-slate-600 dark:text-slate-400">
            <a
              href={release.checksumsUrl || `${release.htmlUrl}`}
              target="_blank"
              rel="noreferrer"
              className="min-h-[44px] sm:min-h-0 inline-flex items-center gap-1 hover:text-[#0369A1] dark:hover:text-[#06B6D4] font-mono"
            >
              <ShieldCheck className="w-3.5 h-3.5" /> SHA256SUMS.txt
            </a>
            <a href={release.htmlUrl} target="_blank" rel="noreferrer" className="min-h-[44px] sm:min-h-0 inline-flex items-center hover:text-[#0369A1] dark:hover:text-[#06B6D4]">
              Release Notes ↗
            </a>
          </div>
        </div>

        <div
          ref={containerRef}
          role="tablist"
          aria-label="Download platform"
          onKeyDown={(e) => {
            const list: VisitorOS[] = ['linux', 'windows', 'android'];
            const idx = list.indexOf(os);
            if (e.key === 'ArrowRight') {
              e.preventDefault();
              setOs(list[(idx + 1) % list.length]);
            } else if (e.key === 'ArrowLeft') {
              e.preventDefault();
              setOs(list[(idx - 1 + list.length) % list.length]);
            }
          }}
          className="relative inline-flex items-center p-1 rounded-xl bg-slate-100 dark:bg-[#0F172A] border border-slate-200 dark:border-slate-800"
        >
          <div
            style={pillStyle}
            className="absolute top-0 left-0 rounded-lg bg-[#0EA5E9]/15 border border-[#0EA5E9]/40 pointer-events-none"
          />
          {(['linux', 'windows', 'android'] as VisitorOS[]).map((item) => (
            <button
              key={item}
              ref={registerItem(item)}
              type="button"
              role="tab"
              aria-selected={os === item}
              tabIndex={os === item ? 0 : -1}
              onClick={() => setOs(item)}
              className={`relative z-10 min-h-[44px] sm:min-h-[36px] px-4 rounded-lg text-xs font-semibold capitalize cursor-pointer ${
                os === item ? 'text-[#0369a1] dark:text-[#38bdf8]' : 'text-slate-600 dark:text-slate-400'
              }`}
            >
              {item}
            </button>
          ))}
        </div>
      </div>

      {os === 'linux' && (
        <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
          {linuxCards.map((c) => {
            const copied = copiedKey === c.key;
            return (
              <div
                key={c.key}
                className="rounded-2xl bg-white dark:bg-[#0F172A] border border-slate-200 dark:border-slate-800 p-5 space-y-4"
              >
                <div className="flex flex-wrap items-start justify-between gap-3">
                  <div className="min-w-0">
                    <h3 className="text-base font-bold text-slate-900 dark:text-white">{c.title}</h3>
                    <p className="text-xs text-slate-600 dark:text-slate-400 font-mono">
                      {c.subtitle}
                      {c.asset && c.asset.size > 0 ? ` • ${formatSize(c.asset.size)}` : ''}
                    </p>
                  </div>
                  {renderAssetLink(c.asset, 'Download')}
                </div>
                <div className="space-y-1.5">
                  <p className="text-[11px] text-slate-600 dark:text-slate-400">{c.caption}</p>
                  <div className="rounded-xl bg-slate-100 dark:bg-[#070B14] border border-slate-200 dark:border-slate-800 p-2.5 flex items-center gap-2">
                    <code className="flex-1 text-[11px] font-mono text-slate-700 dark:text-slate-300 overflow-x-auto whitespace-nowrap select-all">
                      {c.command}
                    </code>
                    <button
                      type="button"
                      onClick={() => void copyCmd(c.key, c.command)}
                      className="min-h-[44px] sm:min-h-[36px] px-2.5 rounded-lg bg-white dark:bg-[#0F172A] border border-slate-200 dark:border-slate-700 text-[11px] font-medium text-slate-700 dark:text-slate-200 inline-flex items-center gap-1 shrink-0 cursor-pointer"
                    >
                      {copied ? (
                        <Check key="check" className="w-3.5 h-3.5 text-[#047857] dark:text-[#10B981] icon-swap-enter" />
                      ) : (
                        <Copy key="copy" className="w-3.5 h-3.5 icon-swap-enter" />
                      )}
                      {copied ? 'Copied' : 'Copy'}
                    </button>
                  </div>
                </div>
              </div>
            );
          })}
        </div>
      )}

      {os === 'windows' && (
        <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
          {[
            { title: 'Windows Installer (.exe)', sub: 'NSIS Setup • x64', asset: release.windows.installer },
            { title: 'Windows Portable (.zip)', sub: 'No install needed • x64', asset: release.windows.portable },
          ].map((w) => (
            <div
              key={w.title}
              className="rounded-2xl bg-white dark:bg-[#0F172A] border border-slate-200 dark:border-slate-800 p-5 flex flex-wrap items-center justify-between gap-4"
            >
              <div className="min-w-0 space-y-1">
                <h3 className="text-base font-bold text-slate-900 dark:text-white">{w.title}</h3>
                <p className="text-xs font-mono text-slate-600 dark:text-slate-400">
                  {w.sub}
                  {w.asset && w.asset.size > 0 ? ` • ${formatSize(w.asset.size)}` : ''}
                </p>
              </div>
              {renderAssetLink(w.asset, 'Download')}
            </div>
          ))}
        </div>
      )}

      {os === 'android' && (
        <div className="rounded-2xl bg-white dark:bg-[#0F172A] border border-slate-200 dark:border-slate-800 p-6 flex flex-wrap items-center justify-between gap-4">
          <div className="flex items-start gap-3">
            <div className="w-11 h-11 rounded-xl bg-[#10B981]/10 border border-[#10B981]/25 flex items-center justify-center shrink-0">
              <Smartphone className="w-5 h-5 text-[#047857] dark:text-[#10B981]" />
            </div>
            <div className="space-y-1">
              <h3 className="text-base font-bold text-slate-900 dark:text-white">
                Android Universal Signed APK
              </h3>
              <p className="text-xs font-mono text-slate-600 dark:text-slate-400">
                arm64-v8a + armeabi-v7a • Embedded Go Core
                {release.android.apk && release.android.apk.size > 0
                  ? ` • ${formatSize(release.android.apk.size)}`
                  : ''}
              </p>
            </div>
          </div>
          {renderAssetLink(release.android.apk, 'Download APK')}
        </div>
      )}
      <span role="status" aria-live="polite" className="sr-only">
        {copyStatus}
      </span>
    </section>
  );
}
