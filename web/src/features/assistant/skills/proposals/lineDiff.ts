// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

/** One line of a comparison: kept, added by the proposal or removed. */
export interface DiffLine {
  kind: 'same' | 'added' | 'removed';
  text: string;
}

/** A text's lines; the newline that ends the last one opens none. */
const lines = (text: string) => (text === '' ? [] : text.replace(/\n$/, '').split('\n'));

/** Above this many cells the table of common lines costs too much; the
 * comparison then shows the old text removed and the new one added. */
const maxCells = 4_000_000;

/** The lines of before and after, by their longest common subsequence:
 * kept lines once, removed ones before the added ones of each change. */
export function lineDiff(before: string, after: string): DiffLine[] {
  const a = lines(before);
  const b = lines(after);
  if (a.length * b.length > maxCells)
    return [
      ...a.map((text) => ({ kind: 'removed' as const, text })),
      ...b.map((text) => ({ kind: 'added' as const, text })),
    ];
  // The longest common lines of a[i..] and b[j..], row i at i * width.
  const width = b.length + 1;
  const common = new Uint32Array((a.length + 1) * width);
  const at = (i: number, j: number) => common[i * width + j] ?? 0;
  for (let i = a.length - 1; i >= 0; i--)
    for (let j = b.length - 1; j >= 0; j--)
      common[i * width + j] =
        a[i] === b[j] ? at(i + 1, j + 1) + 1 : Math.max(at(i + 1, j), at(i, j + 1));
  const out: DiffLine[] = [];
  let i = 0;
  let j = 0;
  while (i < a.length || j < b.length) {
    const removed = a[i];
    const added = b[j];
    if (removed !== undefined && removed === added) {
      out.push({ kind: 'same', text: removed });
      i++;
      j++;
    } else if (removed !== undefined && (added === undefined || at(i + 1, j) >= at(i, j + 1))) {
      out.push({ kind: 'removed', text: removed });
      i++;
    } else {
      out.push({ kind: 'added', text: added ?? '' });
      j++;
    }
  }
  return out;
}
