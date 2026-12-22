// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  DataTable,
  Panel,
  Stack,
  TableBody,
  TableCell,
  TableColumn,
  TableHead,
  TableRow,
} from '@data-insights-ai/ui';
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { regional } from '../../i18n/regional';
import { ErrorText } from '../ErrorText';

/** One person's, conversation's or workflow's use of a limit. */
export interface Use {
  id: string;
  name: string;
  used: number;
}

/**
 * What the busiest used of a limit, most first: each one's name and its
 * use against the limit. The Limits page shows one per limit; an empty
 * list says that nothing used it.
 */
export function UseTable({
  caption,
  subject,
  rows,
  limit,
  none,
}: {
  caption: string;
  /** The first column's heading: who or what used it. */
  subject: string;
  rows: Use[];
  limit: number;
  none: string;
}) {
  const { t, i18n } = useTranslation();
  const count = new Intl.NumberFormat(regional(i18n.language));
  if (rows.length === 0) return <p className="hint">{none}</p>;
  return (
    <DataTable narrow="stack" caption={caption}>
      <TableHead>
        <TableColumn>{subject}</TableColumn>
        <TableColumn align="end">{t('ui.use.used')}</TableColumn>
      </TableHead>
      <TableBody>
        {rows.map((r) => (
          <TableRow key={r.id}>
            <TableCell>{r.name}</TableCell>
            <TableCell align="end" mono label={t('ui.use.used')}>
              {t('ui.use.ofLimit', { used: count.format(r.used), limit: count.format(limit) })}
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </DataTable>
  );
}

/** One limit's panel on the Limits page: its title, what it limits, a
 * failed read and then its facts and use. */
export function LimitPanel({
  title,
  intro,
  error,
  children,
}: {
  title: string;
  intro: ReactNode;
  error: Error | null;
  children: ReactNode;
}) {
  return (
    <Panel title={title} heading={3}>
      <Stack gap={16}>
        <p className="hint">{intro}</p>
        <ErrorText error={error} />
        {children}
      </Stack>
    </Panel>
  );
}
