import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';

const src = (rel: string) => readFileSync(resolve(process.cwd(), 'src', rel), 'utf8');

describe('Batch R02: sidebar drag-drop move and authenticated media URLs', () => {
  it('M-C01: sidebarDragDrop uses PATCH /api/v1/nodes/:id with drive-appropriate root', () => {
    const code = src('layout/sidebarDragDrop.ts');
    expect(code).not.toContain('/api/v1/nodes/move');
    expect(code).toContain("`/api/v1/nodes/${encodeURIComponent(id)}`");
    expect(code).toContain("method: 'PATCH'");
    expect(code).toContain("targetDrive === 'vault' ? 'vault_root' : 'root'");
    expect(code).toContain('if (drive !== targetDrive)');
  });

  it('M-C02: useAuthedMediaUrl always fetches with Bearer token on Desktop/Web and Android', () => {
    const code = src('hooks/useAuthedMediaUrl.ts');
    expect(code).not.toContain('!isNative');
    expect(code).not.toContain('isNativePlatform');
    expect(code).toContain('Authorization: `Bearer ${getLaunchToken()}`');
    expect(code).toContain('URL.createObjectURL(blob)');
  });
});
