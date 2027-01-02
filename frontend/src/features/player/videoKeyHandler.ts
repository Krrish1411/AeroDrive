export function shouldIgnoreVideoKey(e: KeyboardEvent, blockInline: boolean): boolean {
  if (blockInline || e.ctrlKey || e.metaKey || e.altKey) return true;
  const target = e.target as HTMLElement | null;
  const tag = target?.tagName;
  if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || tag === 'BUTTON') return true;
  if (target?.isContentEditable || target?.getAttribute?.('role') === 'textbox') return true;
  return false;
}

export function toggleVideoFullscreen(video: HTMLVideoElement | null): void {
  if (typeof document !== 'undefined' && document.fullscreenElement) {
    void document.exitFullscreen?.().catch(() => undefined);
    return;
  }
  void video?.requestFullscreen?.().catch(() => undefined);
}
