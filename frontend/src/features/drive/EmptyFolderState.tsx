import { FileUp, FolderOpen, FolderPlus } from 'lucide-react';

interface EmptyFolderStateProps {
  searchQuery: string;
  onUploadFiles?: () => void;
  onNewFolder?: () => void;
}

export function EmptyFolderState({
  searchQuery,
  onUploadFiles,
  onNewFolder,
}: EmptyFolderStateProps) {
  return (
    <div className="py-16 px-4 flex flex-col items-center text-center gap-3 aero-enter">
      <div className="w-12 h-12 rounded-2xl bg-elevated border border-[var(--border-subtle)] flex items-center justify-center text-ink-muted">
        <FolderOpen className="w-6 h-6" />
      </div>
      <div className="space-y-1">
        <p className="text-sm font-medium text-ink">
          {searchQuery ? 'No matching files found' : 'This folder is empty'}
        </p>
        <p className="text-xs text-ink-2">
          {searchQuery
            ? 'Try a shorter keyword or clear the search bar.'
            : 'Upload files or create a folder to get started.'}
        </p>
      </div>
      {!searchQuery && (onUploadFiles || onNewFolder) && (
        <div className="flex flex-wrap items-center justify-center gap-2 pt-1">
          {onUploadFiles && (
            <button
              type="button"
              onClick={onUploadFiles}
              className="min-h-[44px] px-4 rounded-xl bg-drive text-canvas text-xs font-semibold inline-flex items-center gap-1.5 active:scale-[0.97] transition-transform duration-150"
            >
              <FileUp className="w-4 h-4" /> Upload Files
            </button>
          )}
          {onNewFolder && (
            <button
              type="button"
              onClick={onNewFolder}
              className="min-h-[44px] px-4 rounded-xl bg-elevated border border-[var(--border-subtle)] text-ink text-xs font-medium inline-flex items-center gap-1.5 hover:bg-hover active:scale-[0.97] transition-transform duration-150"
            >
              <FolderPlus className="w-4 h-4 text-drive" /> New Folder
            </button>
          )}
        </div>
      )}
    </div>
  );
}
