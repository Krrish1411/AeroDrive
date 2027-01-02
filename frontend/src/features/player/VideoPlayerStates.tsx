import { useState } from 'react';
import { Check, Copy, ExternalLink } from 'lucide-react';
import { getCachedMediaSupport } from './videoSupport';

interface VideoStreamErrorViewProps {
  message: string;
  onRetry: () => void;
}

export function VideoStreamErrorView({ message, onRetry }: VideoStreamErrorViewProps) {
  return (
    <div className="p-8 text-center space-y-4">
      <p role="alert" className="text-sm font-medium text-ink">{message}</p>
      <button
        type="button"
        onClick={onRetry}
        className="inline-flex items-center gap-2 min-h-[44px] md:min-h-[42px] px-5 rounded-xl bg-drive text-canvas font-semibold text-sm"
      >
        Retry
      </button>
    </div>
  );
}

interface VideoUnsupportedViewProps {
  extUrl: string;
  onOpenExternal?: () => void;
}

export function VideoUnsupportedView({ extUrl, onOpenExternal }: VideoUnsupportedViewProps) {
  const [copied, setCopied] = useState(false);
  const playerName = getCachedMediaSupport()?.external_player || 'External Player';
  const [copyErr, setCopyErr] = useState(false);
  const copyUrl = () => {
    setCopyErr(false);
    void navigator.clipboard?.writeText(extUrl).then(() => {
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1800);
    }).catch(() => setCopyErr(true));
  };
  return (
    <div className="p-8 text-center space-y-4">
      <p className="text-sm font-medium text-ink">
        This codec (e.g. MKV / HEVC / AC3) is not supported by the built-in web player.
      </p>
      {onOpenExternal ? (
        <button
          type="button"
          onClick={onOpenExternal}
          className="inline-flex items-center gap-2 min-h-[46px] px-5 rounded-xl bg-drive text-canvas font-semibold text-sm"
        >
          <ExternalLink className="w-4 h-4" /> Open in {playerName}
        </button>
      ) : (
        <button
          type="button"
          onClick={copyUrl}
          className="inline-flex items-center gap-2 min-h-[46px] px-5 rounded-xl bg-drive text-canvas font-semibold text-sm"
        >
          {copied ? <Check className="w-4 h-4" /> : <Copy className="w-4 h-4" />}
          {copied ? 'Copied Stream URL' : copyErr ? 'Copy Failed' : 'Copy Stream URL'}
        </button>
      )}
      {copyErr && <p role="alert" className="text-xs text-danger">Could not copy link to clipboard.</p>}
    </div>
  );
}
