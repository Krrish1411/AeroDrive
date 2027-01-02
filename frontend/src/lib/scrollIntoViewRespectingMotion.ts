export function scrollIntoViewRespectingMotion(
  el: Element | null | undefined,
  opts: ScrollIntoViewOptions = { block: 'center', behavior: 'smooth' }
): void {
  if (!el || typeof el.scrollIntoView !== 'function') return;
  const reduced =
    typeof window !== 'undefined' &&
    typeof window.matchMedia === 'function' &&
    window.matchMedia('(prefers-reduced-motion: reduce)').matches;
  el.scrollIntoView({ ...opts, behavior: reduced ? 'auto' : (opts.behavior ?? 'smooth') });
}
