// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  DataTable,
  EmptyState,
  Loading,
  Panel,
  Stack,
  TableBody,
  TableCell,
  TableColumn,
  TableHead,
  TableRow,
  TextField,
} from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { regional } from '../../../i18n/regional';
import { ListFilters } from '../../../ui/lists/ListFilters';
import { ErrorText } from '../../../ui/ErrorText';
import { type AiUsageRow, useAiUsage } from './billingQueries';
import { type UsageGrouping, useUsd } from '..';

/** The current calendar month in UTC, as YYYY-MM. */
export function thisMonth(): string {
  return new Date().toISOString().slice(0, 7);
}

/** What assistants' answers used and cost in a month, by person, channel
 * or model: everyone's for an admin, the caller's own otherwise. name
 * turns a person's or channel's id into words. */
export function UsagePanel({
  title,
  intro,
  groupings,
  name,
}: {
  title: string;
  intro: string;
  groupings: UsageGrouping[];
  name: (by: UsageGrouping, id: string) => string;
}) {
  const { t } = useTranslation();
  const id = useId();
  const [month, setMonth] = useState(thisMonth);
  const [by, setBy] = useState<UsageGrouping>(groupings[0] ?? 'model');
  const usage = useAiUsage(month, by);
  return (
    <Panel title={title} heading={3}>
      <Stack gap={16}>
        <p className="hint">{intro}</p>
        <ListFilters
          label={t('billing.usage.filters')}
          field={
            <TextField
              id={`${id}-month`}
              label={t('billing.usage.month')}
              hint={t('billing.usage.monthHint')}
              type="month"
              pattern="[0-9]{4}-[0-9]{2}"
              value={month}
              onChange={(event) => {
                if (event.target.value) setMonth(event.target.value);
              }}
            />
          }
          choices={[
            {
              name: 'by',
              kind: 'choice',
              label: t('billing.usage.by'),
              value: by,
              values: groupings,
              words: (g) => t(`billing.usage.group.${g}`),
              onChange: (g) => {
                setBy(g as UsageGrouping);
              },
            },
          ]}
        />
        <ErrorText error={usage.error} />
        {usage.isPending && <Loading label={t('ui.loading')} shape="table" />}
        {usage.data?.length === 0 && (
          <EmptyState title={t('billing.usage.none')} body={t('billing.usage.noneBody')} />
        )}
        {usage.data && usage.data.length > 0 && (
          <UsageTable rows={usage.data} by={by} month={month} name={name} />
        )}
      </Stack>
    </Panel>
  );
}

/** The rows of a month's usage, most expensive first. */
function UsageTable({
  rows,
  by,
  month,
  name,
}: {
  rows: AiUsageRow[];
  by: UsageGrouping;
  month: string;
  name: (by: UsageGrouping, id: string) => string;
}) {
  const { t, i18n } = useTranslation();
  const usd = useUsd();
  const count = new Intl.NumberFormat(regional(i18n.language));
  // Evaluations and searches through the API have no channel: each is a row
  // of its own.
  const groupName = (row: { group: string; provider?: string }) => {
    if (by === 'model') return `${row.provider ?? ''} · ${row.group}`;
    if (by === 'channel' && row.group === 'evaluations') return t('billing.usage.evaluations');
    if (by === 'channel' && row.group === 'searches') return t('billing.usage.searches');
    return name(by, row.group);
  };
  return (
    <DataTable narrow="stack" caption={t('billing.usage.caption', { month })}>
      <TableHead>
        <TableColumn>{t(`billing.usage.group.${by}`)}</TableColumn>
        <TableColumn align="end">{t('billing.usage.runs')}</TableColumn>
        <TableColumn align="end">{t('billing.usage.tokens')}</TableColumn>
        <TableColumn align="end">{t('billing.usage.cost')}</TableColumn>
      </TableHead>
      <TableBody>
        {rows.map((row) => (
          <TableRow key={`${row.provider ?? ''}/${row.group}`}>
            <TableCell>{groupName(row)}</TableCell>
            <TableCell align="end" mono label={t('billing.usage.runs')}>
              {count.format(row.runs)}
            </TableCell>
            <TableCell align="end" mono label={t('billing.usage.tokens')}>
              {count.format(row.inputTokens + row.outputTokens)}
            </TableCell>
            <TableCell align="end" mono label={t('billing.usage.cost')}>
              {usd(row.costUsd)}
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </DataTable>
  );
}
