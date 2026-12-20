// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  DataTable,
  Fact,
  FactList,
  Panel,
  Stack,
  TableBody,
  TableCell,
  TableColumn,
  TableHead,
  TableRow,
} from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { useNames } from '../../people/directory';
import { useAiPersonLimits, useAiProviders, useAiUsage } from './billingQueries';
import { PersonLimitsPanel } from './PersonLimitsPanel';
import { thisMonth } from './UsagePanel';
import { useUsd } from '..';

/** The money each person may spend a month on the organization's AI
 * providers: each provider's limit per person, what people spent this
 * month beside their own limits, and the own limits admins give; a part
 * of the Limits page. */
export function MoneyLimits() {
  const { t } = useTranslation();
  const usd = useUsd();
  const person = useNames();
  const month = thisMonth();
  const providers = useAiProviders('organization');
  const own = useAiPersonLimits();
  const spent = useAiUsage(month, 'person');
  const ownOf = (id: string) => own.data?.find((l) => l.userId === id)?.monthlyLimitUsd;
  return (
    <Stack gap={16}>
      <Panel title={t('limits.money.title')} heading={3}>
        <Stack gap={16}>
          <p className="hint">{t('limits.money.intro')}</p>
          <ErrorText error={providers.error ?? own.error ?? spent.error} />
          {providers.data && providers.data.length > 0 && (
            <FactList>
              {providers.data.map((p) => (
                <Fact key={p.id} label={t('limits.money.perPerson', { provider: p.provider })}>
                  {p.personLimitUsd === undefined
                    ? t('billing.keys.noLimit')
                    : usd(p.personLimitUsd)}
                </Fact>
              ))}
            </FactList>
          )}
          {spent.data?.length === 0 && <p className="hint">{t('limits.money.none')}</p>}
          {spent.data && spent.data.length > 0 && (
            <DataTable narrow="stack" caption={t('limits.money.caption', { month })}>
              <TableHead>
                <TableColumn>{t('limits.person')}</TableColumn>
                <TableColumn align="end">{t('limits.money.spent')}</TableColumn>
                <TableColumn align="end">{t('limits.money.own')}</TableColumn>
              </TableHead>
              <TableBody>
                {spent.data.map((row) => {
                  const limit = ownOf(row.group);
                  return (
                    <TableRow key={row.group}>
                      <TableCell>{person(row.group)}</TableCell>
                      <TableCell align="end" mono label={t('limits.money.spent')}>
                        {usd(row.costUsd)}
                      </TableCell>
                      <TableCell
                        align="end"
                        mono={limit !== undefined}
                        label={t('limits.money.own')}
                      >
                        {limit === undefined ? t('limits.money.providersOwn') : usd(limit)}
                      </TableCell>
                    </TableRow>
                  );
                })}
              </TableBody>
            </DataTable>
          )}
        </Stack>
      </Panel>
      <PersonLimitsPanel />
    </Stack>
  );
}
