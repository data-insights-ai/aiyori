// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Fact } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { usePeople } from '../people/directory';

/** The line of a record that an outgoing webhook or a slash command is a
 * trigger on its integration's agent, which has no runtime of its own
 * (ADR 0040, step 3). */
export function useTriggerLine(): (accountId: string) => string {
  const { t } = useTranslation();
  const people = usePeople();
  return (accountId) => t('integrations.trigger.on', { agent: people(accountId).displayName });
}

/** The fact in a trigger's dialog naming its agent, and that each firing
 * is a call in the agents' log. */
export function TriggerAgentFact({ accountId }: { accountId: string }) {
  const { t } = useTranslation();
  const people = usePeople();
  return (
    <Fact label={t('integrations.trigger.agent')}>
      {t('integrations.trigger.agentFact', { agent: people(accountId).displayName })}
    </Fact>
  );
}
