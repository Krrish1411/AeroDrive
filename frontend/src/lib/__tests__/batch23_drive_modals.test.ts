import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';

const src = (rel: string) => readFileSync(resolve(process.cwd(), 'src', rel), 'utf8');

describe('Batch 23 frontend drive explorer — action menus, modals & batch operations', () => {
  it('M2-H19: FileActionMenu measures rendered bounds with useLayoutEffect and caps max-h to viewport', () => {
    const code = src('features/drive/FileActionMenu.tsx');
    expect(code).not.toContain('const menuH = 360;');
    expect(code).toContain('useLayoutEffect');
    expect(code).toContain('menuRef.current.getBoundingClientRect()');
    expect(code).toContain('max-h-[calc(100vh-24px)] overflow-y-auto');
  });

  it('M3-H02: OptimizeFolderModal resets step/error on open/node change and guards runOptimize with busyRef', () => {
    const code = src('features/drive/OptimizeFolderModal.tsx');
    expect(code).toContain('const busyRef = useRef(false);');
    expect(code).toContain('if (busyRef.current || busy) return;');
    expect(code).toMatch(/useEffect\(\(\) => \{\s*setStep\('confirm'\);\s*setError\(null\);\s*\}, \[open, node\.id\]\);/);
  });

  it('M-M52: FileActionMenu suppresses focus restoration when opening a child modal', () => {
    const code = src('features/drive/FileActionMenu.tsx');
    expect(code).toContain('suppressRestoreFocusRef');
    expect(code).toContain('if (!suppressRestoreFocusRef.current) prevFocus?.focus?.();');
  });

  it('M2-M35: MoveFolderModal scrolls focused folder into view on Arrow navigation', () => {
    const code = src('features/drive/MoveFolderModal.tsx');
    expect(code).toContain('folderRefs.current[focusedIdx]?.scrollIntoView({ block: \'nearest\' })');
  });

  it('M3-M31: NewFolderModal resets draft state on reopen and marks error as role="alert"', () => {
    const code = src('features/drive/NewFolderModal.tsx');
    expect(code).toMatch(/if \(!open\) return;\s*setName\(''\);\s*setColor\(''\);\s*setError\(''\);/);
    expect(code).toContain('<p id="new-folder-error" role="alert" className="text-xs text-[var(--status-danger)]">');
  });

  it('M3-M33: RenameModal syncs name and clears error when node changes', () => {
    const code = src('features/drive/RenameModal.tsx');
    expect(code).toContain('useEffect(() => { setName(node.name); setError(null); }, [node.id, node.name]);');
  });

  it('M3-M35 & M3-M72: UploadDecisionModal guards Cancel/Escape while submitting and exposes radiogroup ARIA', () => {
    const code = src('features/drive/UploadDecisionModal.tsx');
    expect(code).toContain('if (!v && !submittingRef.current) onCancel();');
    expect(code).toContain('disabled={submitting}');
    expect(code).toContain('role="radiogroup" aria-label="Upload mode"');
    expect(code).toContain('role="radio"');
    expect(code).toContain("aria-checked={mode === 'zip_folder'}");
    expect(code).toContain("aria-checked={mode === 'individual'}");
  });

  it('M-L40: FileActionMenu and SelectionActionBar guard rapid double-click on Download', () => {
    const menu = src('features/drive/FileActionMenu.tsx');
    const bar = src('features/drive/SelectionActionBar.tsx');
    expect(menu).toContain('if (dlGuardRef.current === node.id) return;');
    expect(bar).toContain('if (dlGuardRef.current === node.id) return;');
  });
});
