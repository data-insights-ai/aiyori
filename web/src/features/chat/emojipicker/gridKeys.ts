// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

/** Where a key moves the focus in a grid of `count` cells, `columns`
 * wide: arrows by one cell or one row, Home and End to the ends;
 * undefined for any other key. */
export function nextCell(
  index: number,
  count: number,
  key: string,
  columns: number,
): number | undefined {
  const last = count - 1;
  const moves: Record<string, number> = {
    ArrowRight: index + 1,
    ArrowLeft: index - 1,
    ArrowDown: index + columns,
    ArrowUp: index - columns,
    Home: 0,
    End: last,
  };
  const to = moves[key];
  return to === undefined ? undefined : Math.min(Math.max(to, 0), last);
}
