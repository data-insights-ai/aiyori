// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Fact, FactList } from '@data-insights-ai/ui';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import { LimitPanel, UseTable } from '../../../ui/lists/UseTable';
import { useChannelLookup } from '../../chat/channels';
import { useNames } from '../../people/directory';
import { invocationKeys } from '../queries';

/** The caps on agents' invocations with the askers and conversations
 * that used most of them in the last hour, for admins. */
export function InvocationLimits() {
  const { t } = useTranslation();
  const person = useNames();
  const channel = useChannelLookup();
  const use = useQuery({
    queryKey: invocationKeys.use,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/agent-invocation-use');
      if (error) fail(error, response);
      return data;
    },
  });
  const channelName = (id: string) => {
    const name = channel(id)?.name;
    return name ? `#${name}` : t('limits.otherConversation');
  };
  return (
    <LimitPanel
      title={t('limits.invocations.title')}
      intro={t('invocations.admin.capsHint')}
      error={use.error}
    >
      {use.data && (
        <>
          <FactList>
            <Fact label={t('invocations.admin.perAsker')}>
              {t('invocations.admin.perHour', { count: use.data.invocationsPerAskerPerHour })}
            </Fact>
            <Fact label={t('invocations.admin.perChannel')}>
              {t('invocations.admin.perHour', { count: use.data.invocationsPerChannelPerHour })}
            </Fact>
          </FactList>
          <UseTable
            caption={t('limits.invocations.askers')}
            subject={t('limits.person')}
            limit={use.data.invocationsPerAskerPerHour}
            rows={use.data.askers.map((u) => ({ ...u, name: person(u.id) }))}
            none={t('limits.invocations.noAskers')}
          />
          <UseTable
            caption={t('limits.invocations.channels')}
            subject={t('limits.conversation')}
            limit={use.data.invocationsPerChannelPerHour}
            rows={use.data.channels.map((u) => ({ ...u, name: channelName(u.id) }))}
            none={t('limits.invocations.noChannels')}
          />
        </>
      )}
    </LimitPanel>
  );
}
