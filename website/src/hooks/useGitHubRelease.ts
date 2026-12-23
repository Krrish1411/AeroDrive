import { useEffect, useState } from 'react';

export interface ReleaseAsset {
  name: string;
  url: string;
  size: number;
}

export type VisitorOS = 'linux' | 'windows' | 'android';

export interface ParsedRelease {
  tag: string;
  name: string;
  publishedAt: string;
  isPrerelease: boolean;
  htmlUrl: string;
  linux: {
    arch: ReleaseAsset | null;
    deb: ReleaseAsset | null;
    rpm: ReleaseAsset | null;
    appImage: ReleaseAsset | null;
  };
  windows: {
    installer: ReleaseAsset | null;
    portable: ReleaseAsset | null;
  };
  android: {
    apk: ReleaseAsset | null;
  };
  checksumsUrl: string | null;
  loading: boolean;
  detectedOS: VisitorOS;
}

const REPO = 'krrish1411/AeroDrive';

function detectOS(): VisitorOS {
  if (typeof navigator === 'undefined') return 'linux';
  const ua = navigator.userAgent;
  if (/Android/i.test(ua)) return 'android';
  if (/Win/i.test(ua)) return 'windows';
  return 'linux';
}

function buildFallback(): ParsedRelease {
  const tag = 'v0.9.0-rc1';
  const ver = '0.9.0-rc1';
  const base = `https://github.com/${REPO}/releases/download/${tag}`;
  return {
    tag,
    name: `AeroDrive ${tag}`,
    publishedAt: '',
    isPrerelease: true,
    htmlUrl: `https://github.com/${REPO}/releases/tag/${tag}`,
    linux: {
      arch: { name: `AeroDrive-${ver}-linux-x86_64.pkg.tar.zst`, url: `${base}/AeroDrive-${ver}-linux-x86_64.pkg.tar.zst`, size: 0 },
      deb: { name: `AeroDrive-${ver}-linux-amd64.deb`, url: `${base}/AeroDrive-${ver}-linux-amd64.deb`, size: 0 },
      rpm: { name: `AeroDrive-${ver}-linux-x86_64.rpm`, url: `${base}/AeroDrive-${ver}-linux-x86_64.rpm`, size: 0 },
      appImage: { name: `AeroDrive-${ver}-linux-x86_64.AppImage`, url: `${base}/AeroDrive-${ver}-linux-x86_64.AppImage`, size: 0 },
    },
    windows: {
      installer: { name: `AeroDrive-${ver}-windows-amd64-setup.exe`, url: `${base}/AeroDrive-${ver}-windows-amd64-setup.exe`, size: 0 },
      portable: { name: `AeroDrive-${ver}-windows-amd64-portable.zip`, url: `${base}/AeroDrive-${ver}-windows-amd64-portable.zip`, size: 0 },
    },
    android: {
      apk: { name: `AeroDrive-${ver}-android-universal.apk`, url: `${base}/AeroDrive-${ver}-android-universal.apk`, size: 0 },
    },
    checksumsUrl: `${base}/SHA256SUMS.txt`,
    loading: false,
    detectedOS: detectOS(),
  };
}

interface GHAsset {
  name: string;
  browser_download_url: string;
  size: number;
}

interface GHRelease {
  tag_name: string;
  name?: string;
  published_at?: string;
  prerelease?: boolean;
  html_url: string;
  assets?: GHAsset[];
}

function parseRelease(data: GHRelease, os: VisitorOS): ParsedRelease {
  const assets = data.assets ?? [];
  const find = (suffix: string): ReleaseAsset | null => {
    const a = assets.find((item) => item.name.toLowerCase().endsWith(suffix.toLowerCase()));
    return a ? { name: a.name, url: a.browser_download_url, size: a.size } : null;
  };
  const sums = assets.find((a) => a.name === 'SHA256SUMS.txt');
  return {
    tag: data.tag_name,
    name: data.name || data.tag_name,
    publishedAt: data.published_at ?? '',
    isPrerelease: Boolean(data.prerelease),
    htmlUrl: data.html_url,
    linux: {
      arch: find('.pkg.tar.zst'),
      deb: find('.deb'),
      rpm: find('.rpm'),
      appImage: find('.AppImage'),
    },
    windows: {
      installer: find('.exe'),
      portable: find('-portable.zip'),
    },
    android: {
      apk: find('.apk'),
    },
    checksumsUrl: sums?.browser_download_url ?? null,
    loading: false,
    detectedOS: os,
  };
}

export function useGitHubRelease(): ParsedRelease {
  const [release, setRelease] = useState<ParsedRelease>(() => ({ ...buildFallback(), loading: true }));

  useEffect(() => {
    let active = true;
    const os = detectOS();
    async function load() {
      try {
        let res = await fetch(`https://api.github.com/repos/${REPO}/releases/latest`);
        if (!res.ok) {
          res = await fetch(`https://api.github.com/repos/${REPO}/releases?per_page=1`);
          if (!res.ok) throw new Error('fallback');
          const list = (await res.json()) as GHRelease[];
          if (active && list[0]) setRelease(parseRelease(list[0], os));
          return;
        }
        const data = (await res.json()) as GHRelease;
        if (active) setRelease(parseRelease(data, os));
      } catch {
        if (active) setRelease(buildFallback());
      }
    }
    void load();
    return () => {
      active = false;
    };
  }, []);

  return release;
}
