import { FileUp, FolderOpen, FolderPlus } from 'lucide-react';
import { Button } from '../../components/ui/button';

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
            <Button
              type="button"
              onClick={onUploadFiles}
              className="min-h-[44px] h-auto px-4 rounded-xl bg-drive text-canvas hover:bg-drive/90 text-xs font-semibold gap-1.5"
            >
              <FileUp className="w-4 h-4" /> Upload Files
            </Button>
          )}
          {onNewFolder && (
            <Button
              type="button"
              variant="outline"
              onClick={onNewFolder}
              className="min-h-[44px] h-auto px-4 rounded-xl bg-elevated border-[var(--border-subtle)] text-ink hover:bg-hover text-xs font-medium gap-1.5"
            >
              <FolderPlus className="w-4 h-4 text-drive" /> New Folder
            </Button>
          )}
        </div>
      )}
    </div>
  );
}
