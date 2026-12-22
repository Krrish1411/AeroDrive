import { useEffect, useState } from 'react';
import { Check, Copy, Download, ExternalLink, X } from 'lucide-react';
import { buildStreamUrl } from '../../lib/api';
import type { DriveType, NodeDTO } from '../../lib/types';
import { VideoPlayer } from './VideoPlayer';
import { PdfViewer } from './PdfViewer';
import { ImageLightbox } from './ImageLightbox';

interface MediaPlayerModalProps {
  node: NodeDTO;
  drive: DriveType;
  onClose: () => void;
}

export default function MediaPlayerModal({ node, drive, onClose }: MediaPlayerModalProps) {
  const [copied, setCopied] = useState(false);
  const streamUrl = buildStreamUrl(drive, node.id);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [onClose]);

  const copyLink = async () => {
    try {
      await navigator.clipboard.writeText(streamUrl);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1800);
    } catch {
      // Clipboard may be blocked in insecure contexts.
    }
  };

  const isPdf = node.mime_type === 'application/pdf' || node.name.toLowerCase().endsWith('.pdf');
  const isImage = node.category === 'photo' || node.mime_type.startsWith('image/');
  const isVideo = node.category === 'video' || node.mime_type.startsWith('video/');
  const isAudio = node.category === 'audio' || node.mime_type.startsWith('audio/');

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/80 p-2 md:p-4">
      <div className="aero-glass rounded-2xl w-full max-w-4xl max-h-[96%] overflow-hidden flex flex-col aero-enter">
        <div className="aero-modal-header flex items-center justify-between gap-2 px-4 py-3 border-b border-[var(--border-subtle)]">
          <p className="text-sm font-medium text-ink truncate flex-1">{node.name}</p>
          <div className="flex items-center gap-1.5 shrink-0">
            <button
              type="button"
              onClick={copyLink}
              className="min-h-[36px] px-2.5 rounded-lg bg-elevated text-xs text-ink-2 inline-flex items-center gap-1.5 hover:bg-hover"
            >
              {copied ? <Check className="w-3.5 h-3.5 text-vault" /> : <Copy className="w-3.5 h-3.5" />}
              <span className="hidden sm:inline">{copied ? 'Copied' : 'Copy Link'}</span>
            </button>
            {isVideo || isAudio ? (
              <a
                href={`vlc://${streamUrl}`}
                className="min-h-[36px] px-3 rounded-lg bg-drive text-canvas font-semibold text-xs inline-flex items-center gap-1.5"
              >
                <ExternalLink className="w-3.5 h-3.5" /> Play in VLC
              </a>
            ) : (
              <a
                href={streamUrl}
                download={node.name}
                className="min-h-[36px] px-3 rounded-lg bg-drive text-canvas font-semibold text-xs inline-flex items-center gap-1.5"
              >
                <Download className="w-3.5 h-3.5" /> Download
              </a>
            )}
            <button
              type="button"
              onClick={onClose}
              aria-label="Close"
              className="min-h-[36px] min-w-[36px] rounded-lg hover:bg-hover inline-flex items-center justify-center text-ink-2"
            >
              <X className="w-4 h-4" />
            </button>
          </div>
        </div>

        <div className="overflow-y-auto flex-1">
          {isVideo ? (
            <VideoPlayer node={node} drive={drive} />
          ) : isPdf ? (
            <PdfViewer node={node} drive={drive} />
          ) : isImage ? (
            <ImageLightbox node={node} drive={drive} />
          ) : (
            <div className="p-8 text-center space-y-3">
              <p className="text-sm text-ink-2">Preview is not available for this file type.</p>
              <a
                href={streamUrl}
                target="_blank"
                rel="noreferrer"
                className="inline-flex items-center gap-2 min-h-[42px] px-4 rounded-xl bg-drive text-canvas text-xs font-semibold"
              >
                <ExternalLink className="w-4 h-4" /> Open Stream URL
              </a>
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
