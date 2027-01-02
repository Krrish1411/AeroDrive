export function computeFileColumns(width: number, listMode: boolean): number {
  if (listMode) return 1;
  if (width >= 1600) return 5;
  if (width >= 1200) return 4;
  if (width >= 720) return 3;
  return 2;
}

export function computeFolderColumns(width: number, listMode: boolean): number {
  if (listMode) return 1;
  if (width >= 1100) return 4;
  if (width >= 720) return 3;
  if (width >= 440) return 2;
  return 1;
}
