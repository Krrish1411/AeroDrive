import { lazy, Suspense, useCallback, useEffect, useRef, useState } from 'react';
import { Tooltip, TooltipContent, TooltipTrigger } from '../components/ui/tooltip';

const CommandPalette = lazy(() =>
  import('../features/drive/CommandPalette').then((m) => ({ default: m.CommandPalette }))
);
import { FolderPlus, Grid3X3, List, PanelLeftClose, PanelLeftOpen, RefreshCw, Search, WifiOff, X } from 'lucide-react';
import { isDesktopPlatform } from '../lib/platform';
import { useDriveStore } from '../stores/useDriveStore';
import { useUiStore } from '../stores/useUiStore';
import { RamUsagePill } from './RamUsagePill';
import { SyncDiagnosticsPopover } from './SyncDiagnosticsPopover';

interface TopCommandBarProps {
  onCreateFolder: () => void;
}

export function TopCommandBar({ onCreateFolder }: TopCommandBarProps) {
  const searchRef = useRef<HTMLInputElement | null>(null);
  const searchTimerRef = useRef<number | null>(null);
  const focusRafRef = useRef<number | null>(null);
  const searchQuery = useDriveStore((s) => s.searchQuery);
  const setSearchQuery = useDriveStore((s) => s.setSearchQuery);
  const viewMode = useDriveStore((s) => s.viewMode);
  const setViewMode = useDriveStore((s) => s.setViewMode);
  const fetchNodes = useDriveStore((s) => s.fetchNodes);
  const offline = useUiStore((s) => s.offline);
  const wsConnected = useUiStore((s) => s.wsConnected);
  const syncState = useUiStore((s) => s.syncState);
  const syncError = useUiStore((s) => s.syncError);
  const lastSyncAt = useUiStore((s) => s.lastSyncAt);
  const lastVfsMsgId = useUiStore((s) => s.lastVfsMsgId);
  const syncRef = useRef<HTMLDivElement | null>(null);
  const [syncOpen, setSyncOpen] = useState(false);
  const [cmdOpen, setCmdOpen] = useState(false);
  const [mobileSearchOpen, setMobileSearchOpen] = useState(false);
  const cmdOpenRef = useRef(false);
  const syncOpenRef = useRef(false);
  const mobileSearchOpenRef = useRef(false);
  cmdOpenRef.current = cmdOpen;
  syncOpenRef.current = syncOpen;
  mobileSearchOpenRef.current = mobileSearchOpen;
  const sidebarCollapsed = useUiStore((s) => s.sidebarCollapsed);
  const toggleSidebarCollapsed = useUiStore((s) => s.toggleSidebarCollapsed);

  const closeMobileSearch = useCallback(() => {
    if (searchTimerRef.current !== null) {
      window.clearTimeout(searchTimerRef.current);
      searchTimerRef.current = null;
    }
    setMobileSearchOpen(false);
    if (useDriveStore.getState().searchQuery) {
      setSearchQuery('');
      void fetchNodes();
    }
  }, [fetchNodes, setSearchQuery]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        if (cmdOpenRef.current) { e.preventDefault(); setCmdOpen(false); return; }
        if (document.querySelector('[role="dialog"], [role="menu"]')) return;
        e.preventDefault();
        setCmdOpen((v) => !v);
      } else if (e.key === 'Escape') {
        if (cmdOpenRef.current) { setCmdOpen(false); return; }
        if (syncOpenRef.current) { setSyncOpen(false); return; }
        if (mobileSearchOpenRef.current) closeMobileSearch();
      }
    };
    const onCloseOverlays = (e: Event) => {
      if (cmdOpenRef.current) { e.preventDefault(); setCmdOpen(false); return; }
      if (syncOpenRef.current) { e.preventDefault(); setSyncOpen(false); return; }
      if (mobileSearchOpenRef.current) { e.preventDefault(); closeMobileSearch(); }
    };
    const onPointerDown = (e: PointerEvent) => {
      const target = e.target as Node;
      if ((target as Element | null)?.closest?.('[data-sync-diagnostics]')) return;
      if (syncRef.current && !syncRef.current.contains(target)) setSyncOpen(false);
    };
    const onPopState = () => setSyncOpen(false);
    window.addEventListener('keydown', onKey);
    window.addEventListener('aerodrive:close-local-overlays', onCloseOverlays);
    document.addEventListener('pointerdown', onPointerDown);
    window.addEventListener('popstate', onPopState);
    return () => {
      window.removeEventListener('keydown', onKey);
      window.removeEventListener('aerodrive:close-local-overlays', onCloseOverlays);
      document.removeEventListener('pointerdown', onPointerDown);
      window.removeEventListener('popstate', onPopState);
    };
  }, [closeMobileSearch]);

  useEffect(() => () => {
    if (searchTimerRef.current !== null) { window.clearTimeout(searchTimerRef.current); searchTimerRef.current = null; }
    if (focusRafRef.current !== null) { window.cancelAnimationFrame(focusRafRef.current); focusRafRef.current = null; }
  }, []);

  return (
    <header className="sticky top-0 z-20 flex flex-nowrap items-center gap-2 sm:gap-2.5 pl-[max(0.75rem,env(safe-area-inset-left,0px))] pr-[max(0.75rem,env(safe-area-inset-right,0px))] md:px-5 pt-[calc(0.625rem+env(safe-area-inset-top,0px))] pb-2.5 bg-surface/90 border-b border-[var(--border-subtle)] overflow-x-clip">
      <button
        type="button"
        onClick={toggleSidebarCollapsed}
        title={sidebarCollapsed ? 'Expand sidebar' : 'Collapse sidebar'}
        aria-label={sidebarCollapsed ? 'Expand sidebar' : 'Collapse sidebar'}
        className="hidden md:inline-flex min-h-[38px] min-w-[38px] rounded-xl bg-elevated border border-[var(--border-subtle)] items-center justify-center hover:bg-hover active:scale-[0.95] text-ink-2 shrink-0"
      >
        {sidebarCollapsed ? <PanelLeftOpen className="w-4 h-4" /> : <PanelLeftClose className="w-4 h-4" />}
      </button>
      {!mobileSearchOpen && (
        <button
          type="button"
          onClick={() => {
            setMobileSearchOpen(true);
            if (focusRafRef.current !== null) window.cancelAnimationFrame(focusRafRef.current);
            focusRafRef.current = window.requestAnimationFrame(() => { focusRafRef.current = null; searchRef.current?.focus(); });
          }}
          aria-label="Search files"
          className="sm:hidden min-h-[44px] min-w-[44px] rounded-xl bg-elevated border border-[var(--border-subtle)] inline-flex items-center justify-center text-ink-2 shrink-0"
        >
          <Search className="w-4 h-4" />
        </button>
      )}
      <div className={`relative flex-1 min-w-0 ${mobileSearchOpen ? 'block' : 'hidden sm:block'}`}>
        <Search className="w-4 h-4 text-ink-muted absolute left-3 top-1/2 -translate-y-1/2 pointer-events-none" />
        <input
          ref={searchRef}
          type="text"
          aria-label="Search files"
          maxLength={256}
          value={searchQuery}
          onChange={(e) => {
            setSearchQuery(e.target.value);
            if (searchTimerRef.current !== null) window.clearTimeout(searchTimerRef.current);
            searchTimerRef.current = window.setTimeout(() => {
              searchTimerRef.current = null;
              void fetchNodes();
            }, 200);
          }}
          placeholder={isDesktopPlatform() ? 'Search files... (Ctrl+K)' : 'Search files...'}
          className="w-full min-h-[44px] sm:min-h-[40px] pl-9 pr-11 sm:pr-16 rounded-xl bg-elevated border border-[var(--border-subtle)] text-xs text-ink placeholder:text-ink-muted focus:border-drive focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-drive"
        />
        {mobileSearchOpen && (
          <button
            type="button"
            onClick={closeMobileSearch}
            aria-label="Close search"
            className="sm:hidden min-h-[44px] min-w-[44px] inline-flex items-center justify-center text-ink-2 absolute right-0 top-1/2 -translate-y-1/2"
          >
            <X className="w-4 h-4" />
          </button>
        )}
        {!mobileSearchOpen && searchQuery.length > 0 && (
          <button
            type="button"
            onClick={() => {
              if (searchTimerRef.current !== null) {
                window.clearTimeout(searchTimerRef.current);
                searchTimerRef.current = null;
              }
              setSearchQuery('');
              void fetchNodes();
              searchRef.current?.focus();
            }}
            aria-label="Clear search"
            className="hidden sm:inline-flex items-center justify-center w-6 h-6 rounded-md text-ink-muted hover:text-ink hover:bg-surface absolute right-14 top-1/2 -translate-y-1/2"
          >
            <X className="w-3.5 h-3.5" />
          </button>
        )}
        <button
          type="button"
          onClick={() => setCmdOpen(true)}
          aria-label="Open command palette"
          className="hidden sm:inline-flex items-center px-1.5 py-0.5 rounded bg-surface border border-[var(--border-subtle)] text-[10px] font-mono text-ink-muted hover:text-ink absolute right-2.5 top-1/2 -translate-y-1/2 aero-press"
        >
          Ctrl K
        </button>
      </div>

      <RamUsagePill />

      <div className={`${mobileSearchOpen ? 'hidden sm:flex' : 'flex'} items-center gap-2 sm:gap-2.5 shrink-0`}>
      {offline ? (
        <div className="inline-flex items-center gap-1.5 px-2.5 min-h-[44px] md:min-h-[34px] rounded-full bg-[var(--status-danger-soft)] text-[11px] font-medium text-danger shrink-0">
          <WifiOff className="w-3.5 h-3.5" /> Offline<span className="hidden sm:inline"> Read-Only</span>
        </div>
      ) : (
        <div ref={syncRef} className="relative shrink-0">
          <button
            type="button"
            aria-expanded={syncOpen}
            aria-haspopup="dialog"
            onClick={() => setSyncOpen((v) => !v)}
            className={`inline-flex items-center gap-1.5 px-2.5 min-h-[44px] md:min-h-[34px] rounded-full text-[11px] font-medium aero-press ${
              syncError
                ? 'bg-[var(--status-danger-soft)] text-danger'
                : 'bg-[var(--accent-vault-soft)] text-vault'
            }`}
          >
            <span className={`w-1.5 h-1.5 rounded-full ${syncError ? 'bg-danger' : 'bg-vault'}`} />
            {syncError ? (
              <>Sync<span className="hidden sm:inline"> issue</span></>
            ) : !wsConnected ? (
              <>Reconnect<span className="hidden sm:inline">ing...</span></>
            ) : syncState === 'synced' ? (
              'Synced'
            ) : syncState === 'syncing' || syncState === 'pulling' ? (
              'Syncing...'
            ) : syncState === 'dirty' ? (
              <>Pending<span className="hidden sm:inline"> sync</span></>
            ) : syncState === 'idle' ? (
              'Ready'
            ) : (
              'Checking...'
            )}
            <RefreshCw className={`w-3 h-3 ${syncState === 'syncing' || syncState === 'pulling' ? 'animate-spin' : ''}`} />
          </button>
          {syncOpen && (
            <SyncDiagnosticsPopover
              syncState={syncState}
              syncError={syncError}
              lastSyncAt={lastSyncAt}
              lastVfsMsgId={lastVfsMsgId}
              onClose={() => setSyncOpen(false)}
            />
          )}
        </div>
      )}

      <Tooltip>
        <TooltipTrigger render={
          <button
            type="button"
            onClick={onCreateFolder}
            aria-label="New Folder"
            className="min-h-[44px] min-w-[44px] md:min-h-[38px] md:min-w-[38px] px-2.5 rounded-xl bg-elevated border border-[var(--border-subtle)] text-xs text-ink inline-flex items-center justify-center gap-1.5 hover:bg-hover shrink-0 aero-press"
          >
            <FolderPlus className="w-4 h-4" />
            <span className="hidden lg:inline">New Folder</span>
          </button>
        } />
        <TooltipContent>New Folder</TooltipContent>
      </Tooltip>

      <button
        type="button"
        onClick={() => setViewMode(viewMode === 'grid' ? 'list' : 'grid')}
        aria-label={viewMode === 'grid' ? 'Switch to List View' : 'Switch to Grid View'}
        className="sm:hidden min-h-[44px] min-w-[44px] rounded-xl bg-elevated border border-[var(--border-subtle)] text-drive inline-flex items-center justify-center shrink-0 aero-press"
      >
        {viewMode === 'grid' ? <List className="w-4 h-4" /> : <Grid3X3 className="w-4 h-4" />}
      </button>
      <div className="hidden sm:inline-flex rounded-xl bg-elevated border border-[var(--border-subtle)] p-0.5 shrink-0">
        <Tooltip>
          <TooltipTrigger render={
            <button
              type="button"
              onClick={() => setViewMode('grid')}
              aria-label="Grid View"
              aria-pressed={viewMode === 'grid'}
              className={`min-h-[44px] min-w-[44px] md:min-h-[32px] md:min-w-[32px] rounded-lg inline-flex items-center justify-center aero-press ${
                viewMode === 'grid' ? 'bg-surface text-drive' : 'text-ink-muted'
              }`}
            >
              <Grid3X3 className="w-4 h-4" />
            </button>
          } />
          <TooltipContent>Grid View</TooltipContent>
        </Tooltip>
        <Tooltip>
          <TooltipTrigger render={
            <button
              type="button"
              onClick={() => setViewMode('list')}
              aria-label="List View"
              aria-pressed={viewMode === 'list'}
              className={`min-h-[44px] min-w-[44px] md:min-h-[32px] md:min-w-[32px] rounded-lg inline-flex items-center justify-center aero-press ${
                viewMode === 'list' ? 'bg-surface text-drive' : 'text-ink-muted'
              }`}
            >
              <List className="w-4 h-4" />
            </button>
          } />
          <TooltipContent>List View</TooltipContent>
        </Tooltip>
      </div>
      </div>
      {cmdOpen && (
        <Suspense fallback={null}>
          <CommandPalette open={cmdOpen} onClose={() => setCmdOpen(false)} onNewFolder={onCreateFolder} />
        </Suspense>
      )}
    </header>
  );
}
