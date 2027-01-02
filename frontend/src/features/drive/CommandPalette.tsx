import { useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { Command } from 'cmdk';
import {
  File,
  Folder,
  FolderPlus,
  Grid3X3,
  HardDrive,
  Lock,
  Palette,
  Search,
  Settings,
  Trash2,
} from 'lucide-react';
import { apiRequest } from '../../lib/api';
import { useAnimatedPresence } from '../../hooks/useAnimatedPresence';
import { formatUserError } from '../../lib/formatUserError';
import { useFocusTrap } from '../../hooks/useFocusTrap';
import { useDriveStore } from '../../stores/useDriveStore';
import { useUiStore } from '../../stores/useUiStore';
import { useVaultStore } from '../../stores/useVaultStore';
import type { NodeDTO, ThemeMode } from '../../lib/types';

interface CommandPaletteProps {
  open: boolean;
  onClose: () => void;
  onNewFolder: () => void;
}

const THEMES: ThemeMode[] = ['dark', 'light', 'high-contrast'];
const ITEM_CLS =
  'flex items-center gap-2.5 px-3 py-2.5 rounded-lg text-xs text-ink cursor-pointer select-none data-[selected=true]:bg-[var(--accent-drive-soft)] data-[selected=true]:text-drive';

export function CommandPalette({ open, onClose, onNewFolder }: CommandPaletteProps) {
  const [query, setQuery] = useState('');
  const [results, setResults] = useState<Array<{ node: NodeDTO; drive: 'normal' | 'vault' }>>([]);
  const [searchError, setSearchError] = useState<string | null>(null);
  const drive = useDriveStore((s) => s.drive);
  const vaultUnlocked = useVaultStore((s) => s.unlocked);
  const items = useDriveStore((s) => s.items);
  const setDrive = useDriveStore((s) => s.setDrive);
  const setViewMode = useDriveStore((s) => s.setViewMode);
  const viewMode = useDriveStore((s) => s.viewMode);
  const fetchNodes = useDriveStore((s) => s.fetchNodes);
  const setActiveView = useUiStore((s) => s.setActiveView);
  const openPlayer = useUiStore((s) => s.openPlayer);
  const theme = useUiStore((s) => s.theme);
  const setTheme = useUiStore((s) => s.setTheme);

  const searchSeqRef = useRef(0);
  const breadcrumbAbortRef = useRef<AbortController | null>(null);
  const dialogRef = useRef<HTMLDivElement | null>(null);
  useFocusTrap(dialogRef, open);
  useEffect(() => () => { breadcrumbAbortRef.current?.abort(); }, []);
  useEffect(() => {
    if (!open) {
      setQuery('');
      setResults([]);
      setSearchError(null);
      return;
    }
    const q = query.trim();
    if (!q) {
      setSearchError(null);
      setResults(items.slice(0, 8).map((node) => ({ node, drive })));
      return;
    }
    setSearchError(null);
    const controller = new AbortController();
    const reqId = ++searchSeqRef.current;
    const drives: Array<'normal' | 'vault'> = vaultUnlocked ? ['normal', 'vault'] : ['normal'];
    const timer = window.setTimeout(() => {
      void Promise.allSettled(
        drives.map((d) =>
          apiRequest<{ items: NodeDTO[] }>(
            `/api/v1/nodes?drive=${d}&q=${encodeURIComponent(q)}&limit=12`,
            { signal: controller.signal }
          ).then((res) => (res.items ?? []).map((node) => ({ node, drive: d })))
        )
      )
        .then((settled) => {
          if (controller.signal.aborted || reqId !== searchSeqRef.current) return;
          const okLists = settled
            .filter((r): r is PromiseFulfilledResult<Array<{ node: NodeDTO; drive: 'normal' | 'vault' }>> => r.status === 'fulfilled')
            .map((r) => r.value);
          if (okLists.length === 0) {
            const firstErr = settled.find((r): r is PromiseRejectedResult => r.status === 'rejected')?.reason;
            setResults([]);
            setSearchError(formatUserError(firstErr, 'Search failed.'));
            return;
          }
          const failedIdx = settled.findIndex((r) => r.status === 'rejected');
          if (failedIdx >= 0) {
            const failedDrive = drives[failedIdx] === 'vault' ? 'Encrypted Vault' : 'Normal Drive';
            setSearchError(`Showing partial results — ${failedDrive} search failed.`);
          } else {
            setSearchError(null);
          }
          setResults(okLists.flat());
        })
        .catch((err: unknown) => {
          if (!controller.signal.aborted && reqId === searchSeqRef.current) {
            setResults([]);
            setSearchError(formatUserError(err, 'Search failed.'));
          }
        });
    }, 180);
    return () => {
      window.clearTimeout(timer);
      controller.abort();
    };
  }, [open, query, drive, items, vaultUnlocked]);

  const { rendered, exiting } = useAnimatedPresence(open);
  if (!rendered) return null;

  const run = (fn: () => void) => {
    onClose();
    fn();
  };

  return createPortal(
    <div
      className={`fixed inset-0 z-[var(--z-modal)] flex items-start justify-center pt-[max(3rem,calc(12vh+env(safe-area-inset-top,0px)))] px-4 pb-[calc(1rem+max(env(safe-area-inset-bottom,0px),var(--aero-kb-inset,0px)))] aero-modal-backdrop ${exiting ? 'aero-backdrop-exit pointer-events-none' : 'aero-backdrop-in'}`}
      onClick={onClose}
      role="presentation"
    >
      <div
        ref={dialogRef}
        role="dialog"
        aria-modal="true"
        aria-label="Command palette"
        onClick={(e) => e.stopPropagation()}
        className={`w-full max-w-lg max-h-full flex flex-col rounded-2xl bg-surface border border-[var(--border-strong)] shadow-2xl overflow-hidden ${exiting ? 'aero-exit pointer-events-none' : 'aero-modal-pop'}`}
      >
        <Command shouldFilter={false} className="w-full">
          <div className="flex items-center gap-2 px-3.5 border-b border-[var(--border-subtle)] focus-within:ring-2 focus-within:ring-inset focus-within:ring-drive/50">
            <Search className="w-4 h-4 text-ink-muted shrink-0" />
            <Command.Input
              autoFocus
              aria-label="Search files or run a command"
              value={query}
              onValueChange={setQuery}
              placeholder="Search files or run a command..."
              className="w-full min-h-[46px] bg-transparent text-sm text-ink placeholder:text-ink-muted focus-visible:outline-none"
            />
            <kbd className="text-[10px] font-mono px-1.5 py-0.5 rounded bg-elevated text-ink-muted border border-[var(--border-subtle)]">
              ESC
            </kbd>
          </div>
          <Command.List className="flex-1 max-h-[55vh] overflow-y-auto p-2 space-y-2">
            {searchError && (
              <p role="alert" className="px-3 py-2 rounded-lg bg-danger/10 border border-danger/30 text-xs text-danger">
                {searchError}
              </p>
            )}
            <Command.Empty className="py-6 text-center text-xs text-ink-muted">
              No matching files or commands.
            </Command.Empty>

            {results.length > 0 && (
              <Command.Group
                heading={results.length >= 12 && query.trim() ? 'Files & Folders · Showing top 12' : 'Files & Folders'}
                className="[&_[cmdk-group-heading]]:px-2 [&_[cmdk-group-heading]]:py-1 [&_[cmdk-group-heading]]:text-[10px] [&_[cmdk-group-heading]]:font-semibold [&_[cmdk-group-heading]]:uppercase [&_[cmdk-group-heading]]:tracking-wider [&_[cmdk-group-heading]]:text-ink-muted"
              >
                {results.map((entry) => (
                  <Command.Item
                    key={`${entry.drive}-${entry.node.id}`}
                    value={`node-${entry.drive}-${entry.node.id}`}
                    className={ITEM_CLS}
                    onSelect={() =>
                      run(() => {
                        if (entry.drive !== drive) setDrive(entry.drive);
                        if (entry.node.node_type === 'folder' || entry.node.node_type === 'zip_folder') {
                          useUiStore.getState().setActiveView(entry.drive === 'vault' ? 'vault' : 'drive');
                          const root = entry.drive === 'vault' ? { id: 'vault_root', name: 'Encrypted Vault' } : { id: 'root', name: 'Normal Drive' };
                          const parentId = entry.node.parent_id;
                          const chain = [root, { id: entry.node.id, name: entry.node.name }];
                          useDriveStore.setState({ parentId: entry.node.id, breadcrumbs: chain, category: 'all', searchQuery: '', hasMore: false, selectedIds: [] });
                          if (parentId && parentId !== root.id) {
                            breadcrumbAbortRef.current?.abort();
                            const ctrl = new AbortController();
                            breadcrumbAbortRef.current = ctrl;
                            void (async () => {
                              const ancestors: Array<{ id: string; name: string }> = [{ id: entry.node.id, name: entry.node.name }];
                              let cur: string | null = parentId;
                              const seen = new Set<string>([entry.node.id]);
                              for (let depth = 0; depth < 16 && cur && cur !== root.id && !seen.has(cur); depth++) {
                                if (ctrl.signal.aborted || useDriveStore.getState().parentId !== entry.node.id) return;
                                seen.add(cur);
                                try {
                                  const res: { node?: NodeDTO } = await apiRequest<{ node?: NodeDTO }>(`/api/v1/nodes/${encodeURIComponent(cur)}?drive=${entry.drive}`, { signal: ctrl.signal });
                                  if (!res.node) break;
                                  ancestors.unshift({ id: res.node.id, name: res.node.name });
                                  cur = res.node.parent_id;
                                } catch { break; }
                              }
                              if (!ctrl.signal.aborted && useDriveStore.getState().parentId === entry.node.id) {
                                useDriveStore.setState({ breadcrumbs: [root, ...ancestors] });
                              }
                            })();
                          }
                          void fetchNodes();
                        } else {
                          openPlayer(entry.node, entry.drive);
                        }
                      })
                    }
                  >
                    {entry.node.node_type === 'folder' || entry.node.node_type === 'zip_folder' ? (
                      <Folder className="w-4 h-4 text-drive shrink-0" />
                    ) : (
                      <File className="w-4 h-4 text-ink-muted shrink-0" />
                    )}
                    <span className="truncate flex-1">{entry.node.name}</span>
                    {entry.drive === 'vault' && (
                      <span className="px-1.5 py-0.5 rounded text-[10px] font-semibold bg-[var(--accent-vault-soft)] text-vault">Vault</span>
                    )}
                  </Command.Item>
                ))}
              </Command.Group>
            )}

            <Command.Group
              heading="Quick Actions"
              className="[&_[cmdk-group-heading]]:px-2 [&_[cmdk-group-heading]]:py-1 [&_[cmdk-group-heading]]:text-[10px] [&_[cmdk-group-heading]]:font-semibold [&_[cmdk-group-heading]]:uppercase [&_[cmdk-group-heading]]:tracking-wider [&_[cmdk-group-heading]]:text-ink-muted"
            >
              <Command.Item value="new-folder" className={ITEM_CLS} onSelect={() => run(onNewFolder)}>
                <FolderPlus className="w-4 h-4 text-drive shrink-0" /> New Folder
              </Command.Item>
              <Command.Item value="refresh-drive" className={ITEM_CLS} onSelect={() => run(() => { void fetchNodes(); })}>
                <Search className="w-4 h-4 text-drive shrink-0" /> Refresh Drive
              </Command.Item>
              {vaultUnlocked && (
                <Command.Item value="lock-vault" className={ITEM_CLS} onSelect={() => run(() => { void useVaultStore.getState().lockNow(false); })}>
                  <Lock className="w-4 h-4 text-vault shrink-0" /> Lock Vault
                </Command.Item>
              )}
              <Command.Item
                value="switch-drive"
                className={ITEM_CLS}
                onSelect={() =>
                  run(() => {
                    const next = drive === 'normal' ? 'vault' : 'normal';
                    setDrive(next);
                    setActiveView(next === 'vault' ? 'vault' : 'drive');
                    void fetchNodes();
                  })
                }
              >
                {drive === 'normal' ? (
                  <Lock className="w-4 h-4 text-vault shrink-0" />
                ) : (
                  <HardDrive className="w-4 h-4 text-drive shrink-0" />
                )}
                Switch to {drive === 'normal' ? 'Encrypted Vault' : 'Normal Drive'}
              </Command.Item>
              <Command.Item
                value="toggle-view"
                className={ITEM_CLS}
                onSelect={() => run(() => setViewMode(viewMode === 'grid' ? 'list' : 'grid'))}
              >
                <Grid3X3 className="w-4 h-4 shrink-0" /> Toggle Grid / List View
              </Command.Item>
              <Command.Item
                value="cycle-theme"
                className={ITEM_CLS}
                onSelect={() =>
                  run(() => {
                    const next = THEMES[(THEMES.indexOf(theme) + 1) % THEMES.length] ?? 'dark';
                    setTheme(next);
                  })
                }
              >
                <Palette className="w-4 h-4 shrink-0" /> Cycle Theme ({theme})
              </Command.Item>
              <Command.Item value="open-trash" className={ITEM_CLS} onSelect={() => run(() => setActiveView('trash'))}>
                <Trash2 className="w-4 h-4 text-warn shrink-0" /> Open Trash &amp; Cleanup
              </Command.Item>
              <Command.Item value="open-settings" className={ITEM_CLS} onSelect={() => run(() => setActiveView('settings'))}>
                <Settings className="w-4 h-4 shrink-0" /> Open Settings
              </Command.Item>
            </Command.Group>
          </Command.List>
        </Command>
      </div>
    </div>,
    document.body
  );
}
