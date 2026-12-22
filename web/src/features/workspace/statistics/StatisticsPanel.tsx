// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  DataTable,
  Fact,
  FactList,
  Loading,
  Panel,
  Stack,
  TableBody,
  TableCell,
  TableColumn,
  TableHead,
  TableRow,
} from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { regional } from '../../../i18n/regional';
import { formatSize } from '../../files';
import { ErrorText } from '../../../ui/ErrorText';
import { zoned } from '../../../ui/when';
import { useStatistics } from '..';

/** Members, active people, messages and storage per week: counts only,
 * newest week first. */
export function StatisticsPanel() {
  const { t, i18n } = useTranslation();
  const stats = useStatistics();
  if (stats.isPending) return <Loading label={t('workspace.stats.loading')} shape="table" />;
  if (stats.isError) return <ErrorText error={stats.error} />;
  const weeks = [...stats.data.weeks].reverse();
  const current = weeks[0];
  const day = new Intl.DateTimeFormat(regional(i18n.language), {
    dateStyle: 'medium',
    ...zoned(stats.data.timeZone),
  });
  const count = new Intl.NumberFormat(regional(i18n.language));
  return (
    <Panel title={t('workspace.stats.title')} heading={3}>
      <Stack gap={16}>
        <p className="hint">{t('workspace.stats.intro', { zone: stats.data.timeZone })}</p>
        <FactList layout="inline">
          <Fact label={t('workspace.stats.members')}>{count.format(current?.members ?? 0)}</Fact>
          <Fact label={t('workspace.stats.activeThisWeek')}>
            {count.format(current?.activeMembers ?? 0)}
          </Fact>
          <Fact label={t('workspace.stats.stored')}>
            {formatSize(stats.data.storedBytes, t, regional(i18n.language))}
          </Fact>
        </FactList>
        <DataTable caption={t('workspace.stats.caption')}>
          <TableHead>
            <TableColumn>{t('workspace.stats.week')}</TableColumn>
            <TableColumn align="end">{t('workspace.stats.members')}</TableColumn>
            <TableColumn align="end">{t('workspace.stats.active')}</TableColumn>
            <TableColumn align="end">{t('workspace.stats.messages')}</TableColumn>
            <TableColumn align="end">{t('workspace.stats.uploaded')}</TableColumn>
          </TableHead>
          <TableBody>
            {weeks.map((w) => (
              <TableRow key={w.start}>
                <TableCell>{day.format(new Date(w.start))}</TableCell>
                <TableCell align="end" mono>
                  {count.format(w.members)}
                </TableCell>
                <TableCell align="end" mono>
                  {count.format(w.activeMembers)}
                </TableCell>
                <TableCell align="end" mono>
                  {count.format(w.messages)}
                </TableCell>
                <TableCell align="end" mono>
                  {formatSize(w.uploadedBytes, t, regional(i18n.language))}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </DataTable>
      </Stack>
    </Panel>
  );
}
