import { ExternalLink } from 'lucide-react';

interface VideoStreamErrorViewProps {
  message: string;
  onRetry: () => void;
}

export function VideoStreamErrorView({ message, onRetry }: VideoStreamErrorViewProps) {
  return (
    <div className="p-8 text-center space-y-4">
      <p className="text-sm font-medium text-ink">{message}</p>
      <button
        type="button"
        onClick={onRetry}
        className="inline-flex items-center gap-2 min-h-[42px] px-5 rounded-xl bg-drive text-canvas font-semibold text-sm"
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
          <ExternalLink className="w-4 h-4" /> Open in VLC / External Player
        </button>
      ) : (
        <a
          href={`vlc://${extUrl}`}
          className="inline-flex items-center gap-2 min-h-[46px] px-5 rounded-xl bg-drive text-canvas font-semibold text-sm"
        >
          <ExternalLink className="w-4 h-4" /> Open in VLC / External Player
        </a>
      )}
    </div>
  );
}
