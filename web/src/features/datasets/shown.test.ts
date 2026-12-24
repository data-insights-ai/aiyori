// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { DataSetColumn, DataSetRow } from './queries';
import { heights } from './view/shapes';
import { axisKey, axisShown, columnsShown, pointsOf } from './shown';

const columns: DataSetColumn[] = [
  { name: 'day', type: 'time' },
  { name: 'open', type: 'number' },
  { name: 'closed', type: 'number' },
];
const row = (id: string, cells: Record<string, unknown>): DataSetRow => ({
  id,
  cells,
  writtenAt: `2026-12-24T0${id}:00:00Z`,
});

test('a shape shows the columns it can draw, and those named that are still there', () => {
  const names = (...args: Parameters<typeof columnsShown>) =>
    columnsShown(...args).map((c) => c.name);
  expect(names(columns, { as: 'table' })).toEqual(['day', 'open', 'closed']);
  expect(names(columns, { as: 'line' })).toEqual(['open', 'closed']);
  expect(names(columns, { as: 'bar', columns: ['closed', 'gone'] })).toEqual(['closed']);
  expect(names(columns, { as: 'number', columns: ['gone'] })).toEqual(['open']);
});

test('a chart runs along the column it names, else the first time column', () => {
  const note: DataSetColumn = { name: 'note', type: 'text' };
  const along = (axis?: string, all = [note, ...columns]) =>
    axisShown(all, { as: 'line', ...(axis && { axis }) })?.name;
  expect(along('note')).toBe('note');
  expect(along()).toBe('day');
  expect(along('gone')).toBe('day');
  expect(along('open')).toBe('day');
  expect(along(undefined, [note])).toBeUndefined();
});

test('points run by the time of the axis, and a value that is missing is a gap', () => {
  const rows = [
    row('3', { day: '2026-12-01', open: 1 }),
    row('2', { day: '2026-12-02' }),
    row('1', { day: 'soon', open: 9 }),
  ];
  const open = columns.slice(1, 2);
  expect(pointsOf(rows, open, columns[0])).toEqual([
    { [axisKey]: '2026-12-01', open: 1 },
    { [axisKey]: '2026-12-02', open: null },
  ]);
  expect(pointsOf(rows, open, undefined).map((p) => p.open)).toEqual([9, null, 1]);
});

test('bars start at zero, or at the lowest value below it', () => {
  expect(heights([5, 10])).toEqual([50, 100]);
  expect(heights([-10, 10])).toEqual([4, 100]);
  expect(heights([0, 0])).toEqual([4, 4]);
});
