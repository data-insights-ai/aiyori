// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { DataSetColumn, DataSetRow } from './queries';

/** How a view shows a data set. */
export const shapes = ['table', 'number', 'line', 'bar'] as const;
export type Shape = (typeof shapes)[number];

/** What a view is told besides the data set's id: the shape, the columns
 * it shows and the one along a chart's axis. Columns that are no longer
 * there are left out; without any the data set's own serve. */
export interface Shown {
  as: Shape;
  columns?: readonly string[];
  /** A text or time column; without it axisShown says. */
  axis?: string;
}

/** The columns a view shows: those named that the data set has and the
 * shape can draw, else the first it can. */
export function columnsShown(all: readonly DataSetColumn[], shown: Shown): DataSetColumn[] {
  const fit = shown.as === 'table' ? all : all.filter((c) => c.type === 'number');
  const named = fit.filter((c) => shown.columns?.includes(c.name));
  if (shown.as === 'number') return (named.length > 0 ? named : fit).slice(0, 1);
  return named.length > 0 ? named : [...fit];
}

/** What a chart runs along: the text or time column it names, else the
 * first time column; undefined is when the rows were written. */
export function axisShown(all: readonly DataSetColumn[], shown: Shown): DataSetColumn | undefined {
  return (
    all.find((c) => c.name === shown.axis && c.type !== 'number') ??
    all.find((c) => c.type === 'time')
  );
}

/** The key of a chart's axis in its points, which no column can have. */
export const axisKey = '@axis';

/** The rows as a chart's points, along its axis: by time when the axis is
 * a time, else in the order they were written. */
export function pointsOf(
  rows: readonly DataSetRow[],
  columns: readonly DataSetColumn[],
  axis: DataSetColumn | undefined,
): Record<string, string | number | null>[] {
  const points = rows
    .map((r) => ({
      [axisKey]: axis ? textOf(r.cells[axis.name]) : r.writtenAt,
      ...Object.fromEntries(columns.map((c) => [c.name, numberOf(r.cells[c.name])])),
    }))
    .reverse();
  if (axis?.type !== 'time') return points;
  const when = (p: (typeof points)[number]) => Date.parse(p[axisKey]);
  return points.filter((p) => !Number.isNaN(when(p))).sort((a, b) => when(a) - when(b));
}

/** The values of a number's column, the oldest first, for its trend. */
export const seriesOf = (rows: readonly DataSetRow[], column: string): number[] =>
  rows
    .map((r) => numberOf(r.cells[column]))
    .filter((n) => n !== null)
    .reverse();

export const textOf = (v: unknown): string =>
  typeof v === 'string' ? v : typeof v === 'number' ? String(v) : '';

const numberOf = (v: unknown): number | null => (typeof v === 'number' ? v : null);
