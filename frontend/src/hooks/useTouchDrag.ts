import { useCallback, useEffect, useRef, useState } from 'react';

interface TouchDragState {
  active: boolean;
  x: number;
  y: number;
  ids: string[];
  label: string;
  hoveredFolderId: string | null;
}

export function useTouchDrag(onDropToFolder: (targetFolderId: string, ids: string[]) => void) {
  const [drag, setDrag] = useState<TouchDragState>({
    active: false,
    x: 0,
    y: 0,
    ids: [],
    label: '',
    hoveredFolderId: null,
  });
  const timerRef = useRef<number | null>(null);
  const activeRef = useRef(false);
  const idsRef = useRef<string[]>([]);
  const hoveredRef = useRef<string | null>(null);
  const startPosRef = useRef<{ x: number; y: number } | null>(null);

  const cancel = useCallback(() => {
    if (timerRef.current !== null) {
      window.clearTimeout(timerRef.current);
      timerRef.current = null;
    }
    activeRef.current = false;
    hoveredRef.current = null;
    startPosRef.current = null;
    setDrag({ active: false, x: 0, y: 0, ids: [], label: '', hoveredFolderId: null });
  }, []);

  const startPending = useCallback((x: number, y: number, ids: string[], label: string) => {
    if (timerRef.current !== null) window.clearTimeout(timerRef.current);
    idsRef.current = ids;
    startPosRef.current = { x, y };
    timerRef.current = window.setTimeout(() => {
      timerRef.current = null;
      activeRef.current = true;
      try { navigator.vibrate?.(15); } catch { /* ignore */ }
      setDrag({ active: true, x, y, ids, label, hoveredFolderId: null });
    }, 260);
  }, []);

  const move = useCallback((x: number, y: number) => {
    if (!activeRef.current && startPosRef.current) {
      if (Math.hypot(x - startPosRef.current.x, y - startPosRef.current.y) > 8) {
        cancel();
        return;
      }
    }
    if (!activeRef.current) return;
    const el = document.elementFromPoint(x, y) as HTMLElement | null;
    const folderEl = el?.closest('[data-drop-folder-id]') as HTMLElement | null;
    const fid = folderEl?.getAttribute('data-drop-folder-id') ?? null;
    const validFid = fid && !idsRef.current.includes(fid) ? fid : null;
    hoveredRef.current = validFid;
    setDrag((prev) => ({ ...prev, x, y, hoveredFolderId: validFid }));
  }, [cancel]);

  const end = useCallback(() => {
    if (timerRef.current !== null) {
      window.clearTimeout(timerRef.current);
      timerRef.current = null;
    }
    if (activeRef.current && hoveredRef.current && idsRef.current.length > 0) {
      try { navigator.vibrate?.(15); } catch { /* ignore */ }
      onDropToFolder(hoveredRef.current, idsRef.current);
    }
    cancel();
  }, [cancel, onDropToFolder]);

  useEffect(() => {
    if (!drag.active) return;
    const onTouchMove = (e: TouchEvent) => {
      if (e.touches.length === 1) {
        e.preventDefault();
        move(e.touches[0].clientX, e.touches[0].clientY);
      }
    };
    const onTouchEnd = () => end();
    const onCancel = () => cancel();
    window.addEventListener('touchmove', onTouchMove, { passive: false });
    window.addEventListener('touchend', onTouchEnd, { passive: true });
    window.addEventListener('touchcancel', onCancel, { passive: true });
    window.addEventListener('blur', onCancel);
    return () => {
      window.removeEventListener('touchmove', onTouchMove);
      window.removeEventListener('touchend', onTouchEnd);
      window.removeEventListener('touchcancel', onCancel);
      window.removeEventListener('blur', onCancel);
    };
  }, [cancel, drag.active, end, move]);

  return { drag, startPending, move, end, cancel };
}
