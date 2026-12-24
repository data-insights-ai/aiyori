// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  DataTable,
  Disclosure,
  Figure,
  FigureNote,
  Sparkline,
  TableBody,
  TableCell,
  TableColumn,
  TableHead,
  TableRow,
  TrendChart,
} from '@data-insights-ai/ui';
import type { TFunction } from 'i18next';
import { useTranslation } from 'react-i18next';

import type { DataSetColumn, DataSetRow } from '../queries';
import { axisKey, pointsOf, seriesOf } from '../shown';
import { useCells } from './useCells';

/** How many values the trend beside a number shows. */
const trendLength = 24;

interface Drawn {
  name: string;
  columns: readonly DataSetColumn[];
  rows: readonly DataSetRow[];
}

/** The rows as a table, the last written first; with `dated` each has when
 * it was written. */
export function RowsTable({ name, columns, rows, dated = false }: Drawn & { dated?: boolean }) {
  const { t } = useTranslation();
  const { cell, time } = useCells();
  return (
    <DataTable caption={name} indexed={false} maxRows={12}>
      <TableHead>
        {dated && <TableColumn>{t('dataSets.view.writtenAt')}</TableColumn>}
        {columns.map((c) => (
          <TableColumn key={c.name} align={c.type === 'number' ? 'end' : 'start'}>
            {c.name}
          </TableColumn>
        ))}
      </TableHead>
      <TableBody>
        {rows.map((r) => (
          <TableRow key={r.id}>
            {dated && (
              <TableCell label={t('dataSets.view.writtenAt')}>{time(r.writtenAt)}</TableCell>
            )}
            {columns.map((c) => (
              <TableCell key={c.name} align={c.type === 'number' ? 'end' : 'start'} label={c.name}>
                {cell(c, r.cells[c.name])}
              </TableCell>
            ))}
          </TableRow>
        ))}
      </TableBody>
    </DataTable>
  );
}

/** The number written last, with how it changed and its trend, unless each
 * row names something of its own (`keyed`): then the others are no past. */
export function NumberFigure({
  column,
  rows,
  keyed,
}: {
  column: DataSetColumn;
  rows: readonly DataSetRow[];
  keyed: boolean;
}) {
  const { t } = useTranslation();
  const { number } = useCells();
  const values = seriesOf(rows, column.name);
  const last = values.at(-1);
  const past = keyed ? [] : values.slice(-trendLength);
  const before = past.at(-2);
  return (
    <Figure
      label={column.name}
      value={last === undefined ? t('dataSets.view.noValue') : number(last)}
    >
      {last !== undefined && before !== undefined && (
        <>
          <FigureNote>{change(last - before, number, t)}</FigureNote>
          <Sparkline
            values={heights(past)}
            highlight={past.length - 1}
            label={t('dataSets.view.trend', {
              count: past.length,
              from: number(past[0] ?? last),
              to: number(last),
            })}
          />
        </>
      )}
    </Figure>
  );
}

function change(by: number, number: (n: number) => string, t: TFunction) {
  if (by === 0) return t('dataSets.view.same');
  return t(by > 0 ? 'dataSets.view.up' : 'dataSets.view.down', { by: number(Math.abs(by)) });
}

/** Each value as a bar's height in percent: from zero up, or from the
 * lowest where some are below zero, and never a bar too low to see. */
export function heights(values: readonly number[]): number[] {
  const lo = Math.min(0, ...values);
  const span = Math.max(0, ...values) - lo;
  return values.map((v) => (span === 0 ? 4 : Math.max(4, ((v - lo) / span) * 100)));
}

const tones = ['series', 'compare', 'highlight', 'muted'] as const;

/** Number columns as lines or bars along the axis, as many as have a tone
 * of their own, and the same rows as a table for who cannot see them. */
export function RowsChart({
  name,
  columns,
  rows,
  axis,
  kind,
}: Drawn & { axis: DataSetColumn | undefined; kind: 'line' | 'bar' }) {
  const { t } = useTranslation();
  const { number, time, date } = useCells();
  const points = pointsOf(rows, columns, axis);
  const formatX = () => {
    const days = new Set(points.map((p) => date(String(p[axisKey]))));
    // A point a day needs no hour, which on a phone leaves room for one date.
    return { formatX: days.size === points.length ? date : time };
  };
  const series = tones.flatMap((tone, i) => {
    const c = columns[i];
    return c ? [{ key: c.name, label: c.name, kind, tone }] : [];
  });
  const left = columns.length - series.length;
  return (
    <>
      <TrendChart
        label={name}
        data={points}
        xKey={axisKey}
        series={series}
        {...(axis?.type !== 'text' && formatX())}
        formatValue={number}
        legend={series.length > 1}
      />
      {left > 0 && <p className="hint">{t('dataSets.view.leftOut', { count: left })}</p>}
      <Disclosure title={t('dataSets.view.asTable')} headingLevel={4}>
        <RowsTable
          name={name}
          columns={axis ? [axis, ...columns] : columns}
          rows={rows}
          dated={!axis}
        />
      </Disclosure>
    </>
  );
}
