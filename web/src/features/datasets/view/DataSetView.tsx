// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, FigureNote, Loading, Stack } from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { isMissing } from '../../../ui/page/missing';
import { useTopic } from '../../../realtime/useTopic';
import { useDateTime } from '../../people/preferences';
import { type DataSet, type DataSetColumn, useDataSet, useDataSetRows } from '../queries';
import { NumberFigure, RowsChart, RowsTable } from './shapes';
import { columnsShown, type Shown } from '../shown';
import { SourceAgreement } from './SourceAgreement';

/** A data set as a table, a number with its trend or a chart: it needs
 * only the id, reads what the reader may see and follows its changes. Who
 * is not among its readers learns that it is restricted, not its name. */
export function DataSetView({
  dataSetId,
  shown = { as: 'table' },
  documentIn,
}: {
  dataSetId: string;
  shown?: Shown;
  /** The conversation of the document it stands in, which the page follows
   * already. */
  documentIn?: string;
}) {
  const { t } = useTranslation();
  const one = useDataSet(dataSetId);
  // Wherever the view stands, the data set's own conversation says when it
  // changes.
  const elsewhere = one.data?.channelId === documentIn ? undefined : one.data?.channelId;
  useTopic(elsewhere && `channel:${elsewhere}`, undefined, false);
  if (one.isPending) return <Loading label={t('ui.loading')} />;
  if (isMissing(one.error)) return <p className="hint">{t('dataSets.view.missing')}</p>;
  if (!one.data) return <ErrorText error={one.error} />;
  return <Standing dataSet={one.data} shown={shown} />;
}

/** The rows of a data set the reader may read, else what keeps them. */
function Standing({ dataSet, shown }: { dataSet: DataSet; shown: Shown }) {
  const { t } = useTranslation();
  switch (dataSet.state) {
    case 'ready':
      return <Rows dataSet={dataSet} shown={shown} />;
    case 'agree':
      return <SourceAgreement dataSet={dataSet} />;
    case 'connect':
      return (
        <Stack gap={8}>
          <p>{t('dataSets.view.connect')}</p>
          <div>
            <Button variant="secondary" size="sm" render={<Link to="/settings/connectors" />}>
              {t('dataSets.view.connectAction')}
            </Button>
          </div>
        </Stack>
      );
    case 'restricted':
    case 'unavailable':
      return <p className="hint">{t(`dataSets.view.${dataSet.state}`)}</p>;
  }
}

function Rows({ dataSet, shown }: { dataSet: DataSet; shown: Shown }) {
  const { t } = useTranslation();
  const list = useDataSetRows(dataSet.id, true);
  const rows = list.data?.pages.flatMap((p) => p.items) ?? [];
  const drawn = { name: dataSet.name ?? '', columns: columnsShown(dataSet.columns ?? [], shown) };
  let body: ReactNode;
  if (list.isPending) body = <Loading label={t('ui.loading')} />;
  else if (!list.data) body = null;
  else if (rows.length === 0) body = <p>{t('dataSets.view.empty')}</p>;
  else if (drawn.columns.length === 0) body = <p>{t('dataSets.view.noNumber')}</p>;
  else body = <Drawn {...drawn} rows={rows} dataSet={dataSet} shown={shown} />;
  return (
    <Stack gap={8}>
      <ErrorText error={list.error} limited={t('dataSets.view.limited')} />
      {body}
      {shown.as === 'table' && list.hasNextPage && (
        <div>
          <Button
            variant="secondary"
            size="sm"
            loading={list.isFetchingNextPage}
            onClick={() => void list.fetchNextPage()}
          >
            {t('dataSets.view.more')}
          </Button>
        </div>
      )}
      <Age dataSet={dataSet} />
    </Stack>
  );
}

function Drawn({
  dataSet,
  shown,
  ...drawn
}: {
  dataSet: DataSet;
  shown: Shown;
  name: string;
  columns: DataSetColumn[];
  rows: Parameters<typeof RowsTable>[0]['rows'];
}) {
  if (shown.as === 'table') return <RowsTable {...drawn} />;
  const [first] = drawn.columns;
  if (shown.as === 'number') {
    const keyed = dataSet.keyColumn !== undefined || dataSet.audience === 'own';
    return first && <NumberFigure column={first} rows={drawn.rows} keyed={keyed} />;
  }
  const axis = dataSet.columns?.find((c) => c.name === shown.axis && c.type !== 'number');
  return <RowsChart {...drawn} axis={axis} kind={shown.as} />;
}

/** When the data was last written, and when and why the last update
 * failed since. One of the setting own is read when it is shown. */
function Age({ dataSet }: { dataSet: DataSet }) {
  const { t } = useTranslation();
  const when = useDateTime();
  const { writtenAt, failure } = dataSet;
  return (
    <>
      {writtenAt && <FigureNote>{t('dataSets.view.written', { at: when(writtenAt) })}</FigureNote>}
      {failure && (
        <FigureNote tone="danger">
          {t('dataSets.view.failed', {
            at: when(failure.at),
            reason: t(`dataSets.failure.${failure.reason}`),
          })}
        </FigureNote>
      )}
    </>
  );
}
