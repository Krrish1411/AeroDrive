import { Suspense, lazy, useCallback, useEffect, useRef, useState } from 'react';
import { formatUserError } from '../../lib/formatUserError';
import { ArrowLeft, ChevronLeft, ChevronRight, Download, ExternalLink, Music, RefreshCw } from 'lucide-react';
import { apiRequest, formatBytes } from '../../lib/api';
import { useDriveStore } from '../../stores/useDriveStore';
import { useVaultStore } from '../../stores/useVaultStore';
import { downloadDriveFile } from '../../lib/download';
import { useUiStore } from '../../stores/useUiStore';
import type { DriveType, NodeDTO } from '../../lib/types';
import { VideoPlayer } from './VideoPlayer';
const PdfViewer = lazy(() => import('./PdfViewer').then((m) => ({ default: m.PdfViewer })));
import { MediaPlayerFooter } from './MediaPlayerFooter';
import { ImageLightbox } from './ImageLightbox';
import { openExternalMedia } from './openExternalMedia';
import { useMediaStreamTicket } from './useMediaStreamTicket';
import { registerOverlayCloseHandler } from '../../lib/androidBackNav';
import { useFocusTrap } from '../../hooks/useFocusTrap';

const VIDEO_EXT_RE = /\.(mp4|m4v|mov|webm|mkv|avi|3gp|ogv)$/i;
const IMAGE_EXT_RE = /\.(jpe?g|png|webp|gif|avif|bmp|heic)$/i;
const AUDIO_EXT_RE = /\.(mp3|m4a|wav|ogg|flac|aac|opus)$/i;

interface MediaPlayerModalProps {
  node: NodeDTO;
  drive: DriveType;
  onClose: () => void;
}

function isGalleryItem(n: NodeDTO): boolean {
  return (
    (n.category === 'photo' || n.category === 'video' || VIDEO_EXT_RE.test(n.name) || IMAGE_EXT_RE.test(n.name)) &&
    n.mime_type !== 'application/pdf' &&
    !n.name.toLowerCase().endsWith('.pdf')
  );
}

export default function MediaPlayerModal({ node: initialNode, drive, onClose }: MediaPlayerModalProps) {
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
  const [currentId, setCurrentId] = useState(initialNode.id);
  const [hudVisible, setHudVisible] = useState(true);
  const [rotation, setRotation] = useState(0);
  const [copied, setCopied] = useState(false);
  const [confirmTrash, setConfirmTrash] = useState(false);

  const navInfo = useDriveStore((s) => {
    if (initialIsPdf) return '0:1';
    let found = -1;
    let count = 0;
    for (let i = 0; i < s.items.length; i++) {
      const it = s.items[i]!;
      if (isGalleryItem(it)) {
        if (it.id === currentId) found = count;
        count++;
      }
    }
    return `${found}:${count}`;
  });
  const [idxStr, lenStr] = navInfo.split(':');
  const idx = Number(idxStr);
  const galleryLen = Number(lenStr);
  const node = initialIsPdf
    ? initialNode
    : useDriveStore.getState().items.find((n) => n.id === currentId) ?? initialNode;
  const hasPrev = idx > 0;
  const hasNext = idx >= 0 && idx < galleryLen - 1;
  const goPrev = useCallback(() => {
    if (initialIsPdf) return;
    const g = useDriveStore.getState().items.filter(isGalleryItem);
    const cur = g.findIndex((n) => n.id === currentId);
    if (cur > 0) { setRotation(0); setConfirmTrash(false); setCurrentId(g[cur - 1].id); }
  }, [initialIsPdf, currentId]);
  const goNext = useCallback(() => {
    if (initialIsPdf) return;
    const g = useDriveStore.getState().items.filter(isGalleryItem);
    const cur = g.findIndex((n) => n.id === currentId);
    if (cur >= 0 && cur < g.length - 1) { setRotation(0); setConfirmTrash(false); setCurrentId(g[cur + 1].id); }
  }, [initialIsPdf, currentId]);

  const isPdf = node.mime_type === 'application/pdf' || node.name.toLowerCase().endsWith('.pdf');
  const isImage = node.category === 'photo' || node.mime_type.startsWith('image/') || IMAGE_EXT_RE.test(node.name);
  const isVideo = node.category === 'video' || node.mime_type.startsWith('video/') || VIDEO_EXT_RE.test(node.name);
  const isAudio = node.category === 'audio' || node.mime_type.startsWith('audio/') || AUDIO_EXT_RE.test(node.name);

  const dialogRef = useRef<HTMLDivElement | null>(null);
  const confirmRef = useRef<HTMLDivElement | null>(null);
  useFocusTrap(dialogRef, !confirmTrash);
  useFocusTrap(confirmRef, confirmTrash);
  useEffect(() => (confirmTrash ? registerOverlayCloseHandler(() => setConfirmTrash(false)) : undefined), [confirmTrash]);

  const handleTrash = useCallback(async () => {
    setConfirmTrash(false);
    try {
      await apiRequest('/api/v1/nodes/trash', { method: 'POST', body: JSON.stringify({ drive, node_ids: [node.id] }) });
      showToast('Moved to Trash', {
        actionLabel: 'Undo',
        onAction: () => {
          void apiRequest('/api/v1/nodes/restore', {
            method: 'POST',
            body: JSON.stringify({ drive, node_ids: [node.id] }),
          })
            .then(() => Promise.all([fetchNodes(), fetchStats()]))
            .catch((err) => showToast(formatUserError(err, 'Restore failed')));
        },
      });
      await Promise.all([fetchNodes(), fetchStats()]);
      onClose();
    } catch (err) { showToast(formatUserError(err, 'Delete failed')); }
  }, [drive, fetchNodes, fetchStats, node.id, onClose, showToast]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const target = e.target as HTMLElement | null;
      const tag = target?.tagName;
      const inInput = tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || Boolean(target?.isContentEditable);
      if (e.key === 'Escape') {
        e.stopPropagation();
        if (confirmTrash) setConfirmTrash(false);
        else onClose();
      } else if (e.key === 'Delete' && !inInput) {
        e.stopPropagation();
        setConfirmTrash(true);
      } else if (!isVideo && !isPdf && !inInput && !confirmTrash && e.key === 'ArrowLeft') { e.stopPropagation(); goPrev(); }
      else if (!isVideo && !isPdf && !inInput && !confirmTrash && e.key === 'ArrowRight') { e.stopPropagation(); goNext(); }
    };
    window.addEventListener('keydown', onKey, true);
    return () => window.removeEventListener('keydown', onKey, true);
  }, [onClose, goPrev, goNext, isVideo, isPdf, confirmTrash]);

  const ticketState = useMediaStreamTicket(drive, node.id, { enabled: !isAudio });
  const streamUrl = ticketState.inlineUrl ?? undefined;
  const externalStreamUrl = ticketState.externalUrl ?? undefined;
  const isTicketReady = Boolean(ticketState.inlineUrl);

  const refreshInlineTicket = useCallback(async () => {
    try {
      await ticketState.refreshInline();
    } catch { /* ignore */ }
  }, [ticketState]);

  const handleOpenExternal = async () => {
    try {
      const url = await ticketState.ensureExternalUrl();
      await openExternalMedia({ drive, url, mime: node.mime_type, showToast });
    } catch (err) {
      showToast(formatUserError(err, 'Unable to create external stream link'));
    }
  };

  const copyLink = async () => {
    try {
      const url = await ticketState.ensureExternalUrl();
      await navigator.clipboard.writeText(url);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1800);
    } catch (err) {
      showToast(formatUserError(err, 'Could not copy link'));
    }
  };

  const handleDownload = async () => {
    try {
      const msg = await downloadDriveFile(drive, node.id, node.name);
      showToast(msg);
    } catch (err) {
      showToast(formatUserError(err, 'Download failed'));
    }
  };

  return (
    <div
      ref={dialogRef}
      role="dialog"
      aria-modal="true"
      aria-label={node.name}
      tabIndex={-1}
      className="fixed inset-0 aero-modal-backdrop bg-black flex flex-col select-none aero-backdrop-in outline-none"
    >
      <div className={isPdf
        ? 'relative shrink-0 z-20 flex items-center gap-2 pl-[max(0.75rem,env(safe-area-inset-left,0px))] pr-[max(0.75rem,env(safe-area-inset-right,0px))] pt-[max(0.75rem,env(safe-area-inset-top,0px))] pb-3 bg-black/95 border-b border-white/10'
        : 'absolute top-0 inset-x-0 z-20 flex items-center gap-2 pl-[max(0.75rem,env(safe-area-inset-left,0px))] pr-[max(0.75rem,env(safe-area-inset-right,0px))] pt-[max(0.75rem,env(safe-area-inset-top,0px))] pb-6 bg-gradient-to-b from-black/80 to-transparent pointer-events-none'
      }>
        <button
          type="button"
          onClick={onClose}
          aria-label="Back"
          className={`aero-media-pill pointer-events-auto h-11 w-11 rounded-full hover:bg-black/80 border border-white/15 inline-flex items-center justify-center text-white shrink-0 transition-opacity duration-200 ${hudVisible || isPdf ? 'opacity-100' : 'opacity-85'}`}
        >
          <ArrowLeft className="w-5 h-5" />
        </button>
        <div className={`min-w-0 flex-1 transition-opacity duration-200 ${hudVisible || isPdf ? 'opacity-100' : 'opacity-0'}`}>
          <p className="text-sm font-medium text-white truncate">{node.name}</p>
          <p className="text-[11px] font-mono tabular-nums text-white/70">{formatBytes(node.size_bytes)}</p>
        </div>
        {idx >= 0 && galleryLen > 1 && (
          <span className={`text-[11px] font-mono tabular-nums px-2.5 py-1 rounded-full bg-white/15 text-white shrink-0 transition-opacity duration-200 ${hudVisible || isPdf ? 'opacity-100' : 'opacity-0'}`}>
            {idx + 1} / {galleryLen}
          </span>
        )}
      </div>

      <div className="flex-1 min-h-0 flex items-center justify-center overflow-hidden">
        {ticketState.error && !isAudio ? (
          <div className="p-8 text-center space-y-3 text-white">
            <p role="alert" className="text-sm text-white/80">{ticketState.error}</p>
            <button type="button" onClick={ticketState.retry} className="inline-flex items-center gap-2 min-h-[44px] md:min-h-[40px] px-4 rounded-xl bg-drive text-canvas text-xs font-semibold">
              <RefreshCw className="w-4 h-4" /> Retry
            </button>
          </div>
        ) : isVideo ? (
          isTicketReady
            ? <VideoPlayer key={node.id} node={node} drive={drive} streamUrl={streamUrl} externalStreamUrl={externalStreamUrl} onOpenExternal={() => void handleOpenExternal()} onRefreshTicket={refreshInlineTicket} onToggleHud={() => setHudVisible((v) => !v)} />
            : <div className="text-xs text-white/70">Loading video stream...</div>
        ) : isAudio ? (
          <div className="w-full max-w-md mx-4 rounded-2xl bg-surface border border-[var(--border-subtle)] p-6 space-y-4 text-center shadow-2xl">
            <div className="mx-auto w-14 h-14 rounded-2xl bg-[var(--accent-drive-soft)] border border-[var(--accent-drive-border)] flex items-center justify-center">
              <Music className="w-7 h-7 text-drive" />
            </div>
            <div className="space-y-1 min-w-0">
              <p className="text-sm font-semibold text-ink break-words">{node.name}</p>
              <p className="text-[11px] font-mono tabular-nums text-ink-muted">{formatBytes(node.size_bytes)}</p>
            </div>
            <p className="text-xs text-ink-2">
              Audio preview is disabled to prevent stream freezes. Download to play locally.
            </p>
            <div className="flex flex-wrap items-center justify-center gap-2 pt-1">
              <button
                type="button"
                onClick={() => void handleDownload()}
                className="min-h-[44px] md:min-h-[40px] px-4 rounded-xl bg-drive text-canvas text-xs font-semibold inline-flex items-center gap-1.5"
              >
                <Download className="w-4 h-4" /> Download
              </button>
            </div>
          </div>
        ) : isPdf ? (
          isTicketReady
            ? <div className="w-full h-full flex-1 min-h-0 overflow-hidden"><Suspense fallback={<div className="p-8 text-xs text-white/70 text-center">Loading PDF viewer...</div>}><PdfViewer key={node.id} node={node} drive={drive} streamUrl={streamUrl} /></Suspense></div>
            : <div className="text-xs text-white/70">Loading PDF stream...</div>
        ) : isImage ? (
          <ImageLightbox key={node.id} node={node} drive={drive} streamUrl={streamUrl} rotation={rotation} isTicketReady={isTicketReady} hudVisible={hudVisible} onPrev={hasPrev ? goPrev : undefined} onNext={hasNext ? goNext : undefined} onClose={onClose} onToggleHud={() => setHudVisible((v) => !v)} />
        ) : (
          <div className="p-8 text-center space-y-3 text-white">
            <p className="text-sm text-white/70">Preview is not available for this file type.</p>
            <button type="button" onClick={() => void handleOpenExternal()} className="inline-flex items-center gap-2 min-h-[44px] md:min-h-[40px] px-4 rounded-xl bg-drive text-canvas text-xs font-semibold">
              <ExternalLink className="w-4 h-4" /> Open Stream URL
            </button>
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

      {confirmTrash && (
        <div ref={confirmRef} role="alertdialog" aria-modal="true" aria-label="Move to Trash" className="fixed inset-x-4 bottom-24 z-30 mx-auto max-w-sm rounded-2xl bg-surface/95 border border-[var(--border-strong)] p-4 shadow-2xl flex items-center justify-between gap-3">
          <p className="text-xs text-ink font-medium truncate">Move &ldquo;{node.name}&rdquo; to Trash?</p>
          <div className="flex items-center gap-2 shrink-0">
            <button type="button" onClick={() => setConfirmTrash(false)} className="min-h-[44px] md:min-h-[36px] px-3 rounded-lg bg-elevated text-ink text-xs font-medium">Cancel</button>
            <button type="button" onClick={() => void handleTrash()} className="min-h-[44px] md:min-h-[36px] px-3 rounded-lg bg-danger-bg text-white text-xs font-semibold">Trash</button>
          </div>
        </div>
      )}

      <MediaPlayerFooter
        isVideo={isVideo}
        isAudio={isAudio}
        isImage={isImage}
        hudVisible={hudVisible}
        copied={copied}
        onDownload={() => void handleDownload()}
        onCopyLink={() => void copyLink()}
        onRotate={() => setRotation((r) => (r + 90) % 360)}
        onOpenExternal={() => void handleOpenExternal()}
        onTrash={() => setConfirmTrash(true)}
      />
    </div>
  );
}
