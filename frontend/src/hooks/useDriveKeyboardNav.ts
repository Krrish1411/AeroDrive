import { useEffect, useRef, type RefObject } from 'react';
import type { NodeDTO } from '../lib/types';

interface UseDriveKeyboardNavOpts {
  nodes: NodeDTO[];
  scopeKey: string;
  cols: number;
  scrollToNodeIndex?: (nodeIndex: number) => void;
  focusedId: string | null;
  setFocusedId: (id: string | null) => void;
  selectedIds: string[];
  setSelectedIds: (ids: string[] | ((prev: string[]) => string[])) => void;
  onOpenNode: (node: NodeDTO) => void;
  onGoUp: () => void;
  canGoUp: boolean;
  containerRef: RefObject<HTMLElement | null>;
  isListView: boolean;
}

function measureGridColumns(container: HTMLElement | null, isListView: boolean): number {
  if (isListView || !container) return 1;
  const els = container.querySelectorAll<HTMLElement>('[data-file-card="true"][data-node-id]');
  if (els.length < 2) return 1;
  const firstTop = els[0].getBoundingClientRect().top;
  let cols = 0;
  for (let i = 0; i < els.length; i++) {
    if (Math.abs(els[i].getBoundingClientRect().top - firstTop) <= 8) cols++;
    else break;
  }
  return Math.max(1, cols);
}

export function useDriveKeyboardNav({
  nodes,
  scopeKey,
  cols: propCols,
  scrollToNodeIndex,
  focusedId,
  setFocusedId,
  selectedIds,
  setSelectedIds,
  onOpenNode,
  onGoUp,
  canGoUp,
  containerRef,
  isListView,
}: UseDriveKeyboardNavOpts): void {
  const anchorIdxRef = useRef<number | null>(null);

  useEffect(() => {
    anchorIdxRef.current = null;
  }, [scopeKey]);

  useEffect(() => {
    if (selectedIds.length === 0) anchorIdxRef.current = null;
  }, [selectedIds.length]);

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.isComposing || e.keyCode === 229) return;
      const target = e.target as HTMLElement | null;
      if (target) {
        const tag = target.tagName;
        if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || target.isContentEditable) return;
      }
      if (document.querySelector('[role="dialog"], [role="menu"], [role="listbox"]')) return;
      if (e.altKey || e.ctrlKey || e.metaKey) return;

      if (e.key === 'Backspace') {
        if (canGoUp) {
          e.preventDefault();
          onGoUp();
        }
        return;
      }

      if (nodes.length === 0) return;

      if (e.key === 'Enter') {
        if (!focusedId) return;
        const node = nodes.find((n) => n.id === focusedId);
        if (node) {
          e.preventDefault();
          onOpenNode(node);
        }
        return;
      }

      if (!['ArrowRight', 'ArrowLeft', 'ArrowDown', 'ArrowUp'].includes(e.key)) return;
      e.preventDefault();

      const curIdx = focusedId ? nodes.findIndex((n) => n.id === focusedId) : -1;
      const cols = propCols >= 1 ? propCols : measureGridColumns(containerRef.current, isListView);
      let nextIdx = curIdx;

      if (curIdx < 0) {
        nextIdx = 0;
      } else if (e.key === 'ArrowRight') {
        nextIdx = Math.min(nodes.length - 1, curIdx + 1);
      } else if (e.key === 'ArrowLeft') {
        nextIdx = Math.max(0, curIdx - 1);
      } else if (e.key === 'ArrowDown') {
        nextIdx = Math.min(nodes.length - 1, curIdx + cols);
      } else if (e.key === 'ArrowUp') {
        nextIdx = Math.max(0, curIdx - cols);
      }

      const nextNode = nodes[nextIdx];
      if (!nextNode) return;
      setFocusedId(nextNode.id);

      if (e.shiftKey) {
        if (anchorIdxRef.current === null) anchorIdxRef.current = curIdx >= 0 ? curIdx : nextIdx;
        const [lo, hi] = [Math.min(anchorIdxRef.current, nextIdx), Math.max(anchorIdxRef.current, nextIdx)];
        const rangeIds = nodes.slice(lo, hi + 1).map((n) => n.id);
        setSelectedIds(rangeIds);
      } else {
        anchorIdxRef.current = nextIdx;
        setSelectedIds([nextNode.id]);
      }

      if (scrollToNodeIndex) {
        scrollToNodeIndex(nextIdx);
      }
      requestAnimationFrame(() => {
        const cardEl = containerRef.current?.querySelector<HTMLElement>(
          `[data-file-card="true"][data-node-id="${CSS.escape(nextNode.id)}"]`
        );
        cardEl?.scrollIntoView({ block: 'nearest' });
      });
    };

    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [nodes, scopeKey, propCols, scrollToNodeIndex, focusedId, setFocusedId, selectedIds, setSelectedIds, onOpenNode, onGoUp, canGoUp, containerRef, isListView]);
}
