// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Fact, FactList } from '@data-insights-ai/ui';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import { LimitPanel, UseTable } from '../../../ui/lists/UseTable';
import { useNames } from '../../people/directory';
import { billingKeys } from '..';

/** The runs each person may start in an hour, with the people who
 * started most of them in the last hour; a part of the Limits page. */
export function RunLimits() {
  const { t } = useTranslation();
  const person = useNames();
  const use = useQuery({
    queryKey: billingKeys.runUse,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/ai-run-use');
      if (error) fail(error, response);
      return data;
    },
  });
  return (
    <LimitPanel title={t('limits.runs.title')} intro={t('limits.runs.intro')} error={use.error}>
      {use.data && (
        <>
          <FactList>
            <Fact label={t('limits.runs.perPerson')}>
              {t('limits.perHour', { count: use.data.runsPerPersonPerHour })}
            </Fact>
          </FactList>
          <UseTable
            caption={t('limits.runs.people')}
            subject={t('limits.person')}
            limit={use.data.runsPerPersonPerHour}
            rows={use.data.people.map((u) => ({ ...u, name: person(u.id) }))}
            none={t('limits.noneThisHour')}
          />
        </>
      )}
    </LimitPanel>
  );
}
