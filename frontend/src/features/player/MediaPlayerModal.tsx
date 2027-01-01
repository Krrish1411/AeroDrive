import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { ArrowLeft, Check, ChevronLeft, ChevronRight, Copy, Download, ExternalLink, Music, RotateCw, Trash2 } from 'lucide-react';
import { apiRequest, buildStreamUrl, formatBytes } from '../../lib/api';
import { buildTicketedStreamUrl, fetchStreamTicket } from '../../lib/streamTickets';
import { useDriveStore } from '../../stores/useDriveStore';
import { useVaultStore } from '../../stores/useVaultStore';
import { downloadDriveFile } from '../../lib/download';
import { useUiStore } from '../../stores/useUiStore';
import type { DriveType, NodeDTO } from '../../lib/types';
import { VideoPlayer } from './VideoPlayer';
import { PdfViewer } from './PdfViewer';
import { ImageLightbox } from './ImageLightbox';

const VIDEO_EXT_RE = /\.(mp4|m4v|mov|webm|mkv|avi|3gp|ogv)$/i;
const IMAGE_EXT_RE = /\.(jpe?g|png|webp|gif|avif|bmp|heic)$/i;
const AUDIO_EXT_RE = /\.(mp3|m4a|wav|ogg|flac|aac|opus)$/i;

interface MediaPlayerModalProps {
  node: NodeDTO;
  drive: DriveType;
  onClose: () => void;
}

export default function MediaPlayerModal({ node: initialNode, drive, onClose }: MediaPlayerModalProps) {
  const items = useDriveStore((s) => s.items);
  const fetchNodes = useDriveStore((s) => s.fetchNodes);
  const fetchStats = useDriveStore((s) => s.fetchStats);
  const showToast = useUiStore((s) => s.showToast);
  const vaultUnlocked = useVaultStore((s) => s.unlocked);
  useEffect(() => {
    if (drive === 'vault' && !vaultUnlocked) {
      onClose();
    }
  }, [drive, vaultUnlocked, onClose]);

  const initialIsPdf = initialNode.mime_type === 'application/pdf' || initialNode.name.toLowerCase().endsWith('.pdf');
  const gallery = useMemo(
    () =>
      initialIsPdf
        ? [initialNode]
        : items.filter(
            (n) =>
              (n.category === 'photo' || n.category === 'video' || VIDEO_EXT_RE.test(n.name) || IMAGE_EXT_RE.test(n.name)) &&
              n.mime_type !== 'application/pdf' &&
              !n.name.toLowerCase().endsWith('.pdf')
          ),
    [items, initialIsPdf, initialNode],
  );
  const [currentId, setCurrentId] = useState(initialNode.id);
  const [hudVisible, setHudVisible] = useState(true);
  const [rotation, setRotation] = useState(0);
  const [copied, setCopied] = useState(false);

  const idx = gallery.findIndex((n) => n.id === currentId);
  const node = idx >= 0 ? gallery[idx] : initialNode;
  const hasPrev = idx > 0;
  const hasNext = idx >= 0 && idx < gallery.length - 1;
  const goPrev = useCallback(() => {
    if (idx > 0) {
      setRotation(0);
      setCurrentId(gallery[idx - 1].id);
    }
  }, [gallery, idx]);
  const goNext = useCallback(() => {
    if (idx >= 0 && idx < gallery.length - 1) {
      setRotation(0);
      setCurrentId(gallery[idx + 1].id);
    }
  }, [gallery, idx]);

  const isPdf = node.mime_type === 'application/pdf' || node.name.toLowerCase().endsWith('.pdf');
  const isImage = node.category === 'photo' || node.mime_type.startsWith('image/') || IMAGE_EXT_RE.test(node.name);
  const isVideo = node.category === 'video' || node.mime_type.startsWith('video/') || VIDEO_EXT_RE.test(node.name);
  const isAudio = node.category === 'audio' || node.mime_type.startsWith('audio/') || AUDIO_EXT_RE.test(node.name);

  const dialogRef = useRef<HTMLDivElement | null>(null);
  useEffect(() => {
    const prev = document.activeElement as HTMLElement | null;
    dialogRef.current?.focus();
    return () => { prev?.focus?.(); };
  }, []);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') { e.stopPropagation(); onClose(); }
      else if (e.key === 'Delete') { e.stopPropagation(); }
      else if (!isVideo && e.key === 'ArrowLeft') { e.stopPropagation(); goPrev(); }
      else if (!isVideo && e.key === 'ArrowRight') { e.stopPropagation(); goNext(); }
    };
    window.addEventListener('keydown', onKey, true);
    return () => window.removeEventListener('keydown', onKey, true);
  }, [onClose, goPrev, goNext, isVideo]);

  type ScopedTicket = { nodeId: string; token: string } | null;
  const [ticket, setTicket] = useState<ScopedTicket>(null);
  const [externalTicket, setExternalTicket] = useState<ScopedTicket>(null);
  const [ticketSettledFor, setTicketSettledFor] = useState<string | null>(null);
  useEffect(() => {
    let active = true;
    const targetId = node.id;
    let refreshTimer: number | undefined;
    const scheduleInlineRefresh = () => {
      window.clearTimeout(refreshTimer);
      refreshTimer = window.setTimeout(() => {
        if (!active) return;
        void fetchStreamTicket(drive, targetId, 'inline')
          .then((t) => { if (active) { setTicket({ nodeId: targetId, token: t }); scheduleInlineRefresh(); } })
          .catch(() => undefined);
      }, 115 * 60 * 1000);
    };
    const safetyTimer = window.setTimeout(() => { if (active) setTicketSettledFor(targetId); }, 2500);
    void fetchStreamTicket(drive, targetId, 'inline')
      .then((t) => { if (active) { setTicket({ nodeId: targetId, token: t }); scheduleInlineRefresh(); } })
      .catch(() => undefined)
      .finally(() => { window.clearTimeout(safetyTimer); if (active) setTicketSettledFor(targetId); });
    void fetchStreamTicket(drive, targetId, 'external')
      .then((t) => { if (active) setExternalTicket({ nodeId: targetId, token: t }); })
      .catch(() => undefined);
    return () => { active = false; window.clearTimeout(safetyTimer); window.clearTimeout(refreshTimer); };
  }, [drive, node.id]);
  const activeTicket = ticket?.nodeId === node.id ? ticket.token : null;
  const activeExternalTicket = externalTicket?.nodeId === node.id ? externalTicket.token : null;
  const isTicketReady = ticketSettledFor === node.id;
  const streamUrl = activeTicket ? buildTicketedStreamUrl(drive, node.id, activeTicket) : buildStreamUrl(drive, node.id);
  const externalStreamUrl = activeExternalTicket ? buildTicketedStreamUrl(drive, node.id, activeExternalTicket) : streamUrl;

  const handleOpenExternal = async () => {
    if (drive === 'vault') {
      useVaultStore.getState().markFilePickerOpened();
      window.setTimeout(() => useVaultStore.getState().markFilePickerClosed(), 5000);
    }
    const wailsOpen = (window as unknown as {
      go?: { main?: { DesktopBridge?: { OpenExternalPlayer?: (u: string) => Promise<void> } } };
    }).go?.main?.DesktopBridge?.OpenExternalPlayer;
    if (typeof wailsOpen === 'function') {
      try {
        await wailsOpen(externalStreamUrl);
        showToast('Opened in external player');
      } catch (err) {
        showToast(err instanceof Error ? err.message : 'No external player found (install VLC or mpv)');
      }
      return;
    }
    window.location.href = `vlc://${externalStreamUrl}`;
  };

  const copyLink = async () => {
    try {
      const t = activeExternalTicket ?? await fetchStreamTicket(drive, node.id, 'external');
      const url = buildTicketedStreamUrl(drive, node.id, t);
      await navigator.clipboard.writeText(url);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1800);
    } catch { /* ignore */ }
  };

  const handleTrash = async () => {
    try {
      await apiRequest('/api/v1/nodes/trash', { method: 'POST', body: JSON.stringify({ drive, node_ids: [node.id] }) });
      showToast('Moved to Trash', {
        actionLabel: 'Undo',
        onAction: () => {
          void apiRequest('/api/v1/nodes/restore', {
            method: 'POST',
            body: JSON.stringify({ drive, node_ids: [node.id] }),
          }).then(() => Promise.all([fetchNodes(), fetchStats()]));
        },
      });
      await Promise.all([fetchNodes(), fetchStats()]);
      onClose();
    } catch (err) { showToast(err instanceof Error ? err.message : 'Delete failed'); }
  };

  const handleDownload = async () => {
    try {
      const msg = await downloadDriveFile(drive, node.id, node.name);
      showToast(msg);
    } catch (err) {
      showToast(err instanceof Error ? err.message : 'Download failed');
    }
  };

  return (
    <div
      ref={dialogRef}
      role="dialog"
      aria-modal="true"
      aria-label={node.name}
      tabIndex={-1}
      className="fixed inset-0 z-50 bg-black flex flex-col select-none aero-backdrop-in outline-none"
    >
      <div className={isPdf
        ? 'relative shrink-0 z-20 flex items-center gap-2 px-4 pt-[max(0.75rem,calc(0.5rem+env(safe-area-inset-top,0px)))] pb-3 bg-black/95 border-b border-white/10'
        : 'absolute top-0 inset-x-0 z-20 flex items-center gap-2 px-3 pt-[max(2rem,calc(0.65rem+env(safe-area-inset-top,0px)))] pb-6 bg-gradient-to-b from-black/80 to-transparent pointer-events-none'
      }>
        <button
          type="button"
          onClick={onClose}
          aria-label="Back"
          className={`pointer-events-auto h-10 w-10 rounded-full bg-black/55 hover:bg-black/75 border border-white/15 backdrop-blur-md inline-flex items-center justify-center text-white shrink-0 transition-opacity duration-200 ${hudVisible || isPdf ? 'opacity-100' : 'opacity-85'}`}
        >
          <ArrowLeft className="w-5 h-5" />
        </button>
        <div className={`min-w-0 flex-1 transition-opacity duration-200 ${hudVisible || isPdf ? 'opacity-100' : 'opacity-0'}`}>
          <p className="text-sm font-medium text-white truncate">{node.name}</p>
          <p className="text-[11px] font-mono text-white/70">{formatBytes(node.size_bytes)}</p>
        </div>
        {idx >= 0 && gallery.length > 1 && (
          <span className={`text-[11px] font-mono px-2.5 py-1 rounded-full bg-white/15 text-white shrink-0 transition-opacity duration-200 ${hudVisible || isPdf ? 'opacity-100' : 'opacity-0'}`}>
            {idx + 1} / {gallery.length}
          </span>
        )}
      </div>

      <div className="flex-1 min-h-0 flex items-center justify-center overflow-hidden">
        {isVideo ? (
          isTicketReady ? (
            <VideoPlayer key={node.id} node={node} drive={drive} streamUrl={streamUrl} externalStreamUrl={externalStreamUrl} onOpenExternal={() => void handleOpenExternal()} onToggleHud={() => setHudVisible((v) => !v)} />
          ) : (
            <div className="text-xs text-white/70">Loading video stream...</div>
          )
        ) : isAudio ? (
          <div className="w-full max-w-md mx-4 rounded-2xl bg-surface border border-[var(--border-subtle)] p-6 space-y-4 text-center shadow-2xl">
            <div className="mx-auto w-14 h-14 rounded-2xl bg-[var(--accent-drive-soft)] border border-[var(--accent-drive-border)] flex items-center justify-center">
              <Music className="w-7 h-7 text-drive" />
            </div>
            <div className="space-y-1 min-w-0">
              <p className="text-sm font-semibold text-ink break-words">{node.name}</p>
              <p className="text-[11px] font-mono text-ink-muted">{formatBytes(node.size_bytes)}</p>
            </div>
            <p className="text-xs text-ink-2">
              Audio preview is disabled to prevent stream freezes. Download to play locally.
            </p>
            <div className="flex flex-wrap items-center justify-center gap-2 pt-1">
              <button
                type="button"
                onClick={() => void handleDownload()}
                className="min-h-[40px] px-4 rounded-xl bg-drive text-canvas text-xs font-semibold inline-flex items-center gap-1.5"
              >
                <Download className="w-4 h-4" /> Download
              </button>
              <button
                type="button"
                onClick={() => void handleOpenExternal()}
                className="hidden md:inline-flex min-h-[40px] px-4 rounded-xl bg-elevated border border-[var(--border-subtle)] hover:bg-hover text-ink text-xs font-medium items-center gap-1.5"
              >
                <ExternalLink className="w-4 h-4" /> Play in VLC
              </button>
            </div>
          </div>
        ) : isPdf ? (
          <div className="w-full h-full flex-1 min-h-0 overflow-hidden"><PdfViewer key={node.id} node={node} drive={drive} streamUrl={streamUrl} /></div>
        ) : isImage ? (
          <ImageLightbox key={node.id} node={node} drive={drive} streamUrl={streamUrl} rotation={rotation} isTicketReady={isTicketReady} hudVisible={hudVisible} onPrev={hasPrev ? goPrev : undefined} onNext={hasNext ? goNext : undefined} onClose={onClose} onToggleHud={() => setHudVisible((v) => !v)} />
        ) : (
          <div className="p-8 text-center space-y-3 text-white">
            <p className="text-sm text-white/70">Preview is not available for this file type.</p>
            <a href={streamUrl} target="_blank" rel="noreferrer" className="inline-flex items-center gap-2 min-h-[42px] px-4 rounded-xl bg-drive text-canvas text-xs font-semibold">
              <ExternalLink className="w-4 h-4" /> Open Stream URL
            </a>
          </div>
        )}
      </div>

      {hasPrev && hudVisible && (
        <button type="button" onClick={goPrev} aria-label="Previous" className="hidden md:inline-flex fixed left-3 top-1/2 -translate-y-1/2 z-20 min-h-[44px] min-w-[44px] rounded-full bg-black/50 hover:bg-black/80 items-center justify-center text-white">
          <ChevronLeft className="w-6 h-6" />
        </button>
      )}
      {hasNext && hudVisible && (
        <button type="button" onClick={goNext} aria-label="Next" className="hidden md:inline-flex fixed right-3 top-1/2 -translate-y-1/2 z-20 min-h-[44px] min-w-[44px] rounded-full bg-black/50 hover:bg-black/80 items-center justify-center text-white">
          <ChevronRight className="w-6 h-6" />
        </button>
      )}

      <div className={`${isVideo ? 'shrink-0 bg-surface/95 border-t border-[var(--border-subtle)] pt-2 pb-[calc(0.65rem+env(safe-area-inset-bottom,0px))]' : `absolute bottom-0 inset-x-0 z-20 pt-6 pb-[calc(0.75rem+env(safe-area-inset-bottom,0px))] bg-gradient-to-t from-black/80 to-transparent transition-opacity duration-200 ${hudVisible ? 'opacity-100' : 'opacity-0 pointer-events-none'}`} flex items-center justify-center gap-2 sm:gap-4 px-4`}>
        <button type="button" onClick={() => void handleDownload()} className="min-h-[40px] px-3 rounded-full bg-white/10 hover:bg-white/20 text-white text-xs font-medium inline-flex items-center gap-1.5">
          <Download className="w-4 h-4" /> <span className="hidden sm:inline">Download</span>
        </button>
        <button type="button" onClick={() => void copyLink()} className="min-h-[40px] px-3 rounded-full bg-white/10 hover:bg-white/20 text-white text-xs font-medium inline-flex items-center gap-1.5">
          {copied ? <Check className="w-4 h-4 text-vault" /> : <Copy className="w-4 h-4" />} <span className="hidden sm:inline">{copied ? 'Copied' : 'Copy Link'}</span>
        </button>
        {isImage && (
          <button type="button" onClick={() => setRotation((r) => (r + 90) % 360)} className="min-h-[40px] px-3 rounded-full bg-white/10 hover:bg-white/20 text-white text-xs font-medium inline-flex items-center gap-1.5">
            <RotateCw className="w-4 h-4" /> <span className="hidden sm:inline">Rotate</span>
          </button>
        )}
        {(isVideo || isAudio) && (
          <button type="button" onClick={() => void handleOpenExternal()} className="min-h-[40px] px-3 rounded-full bg-drive text-canvas text-xs font-semibold inline-flex items-center gap-1.5">
            <ExternalLink className="w-4 h-4" /> Play in VLC
          </button>
        )}
        <button type="button" onClick={() => void handleTrash()} className="min-h-[40px] px-3 rounded-full bg-white/10 hover:bg-danger/80 text-white text-xs font-medium inline-flex items-center gap-1.5">
          <Trash2 className="w-4 h-4" /> <span className="hidden sm:inline">Delete</span>
        </button>
      </div>
    </div>
  );
}
