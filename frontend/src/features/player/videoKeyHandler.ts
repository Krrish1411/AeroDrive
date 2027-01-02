export function shouldIgnoreVideoKey(e: KeyboardEvent, blockInline: boolean): boolean {
  if (blockInline || e.ctrlKey || e.metaKey || e.altKey) return true;
  const tag = (e.target as HTMLElement | null)?.tagName;
  if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || tag === 'BUTTON') return true;
  return false;
}

export function toggleVideoFullscreen(video: HTMLVideoElement | null): void {
  if (typeof document !== 'undefined' && document.fullscreenElement) {
    void document.exitFullscreen?.().catch(() => undefined);
    return;
  }
  void video?.requestFullscreen?.().catch(() => undefined);
}
