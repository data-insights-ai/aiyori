// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Entry, EntryDetail, EntryEnd, StatusPill } from '@data-insights-ai/ui';
import type { InfiniteData, UseInfiniteQueryResult } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';

import { regional } from '../../i18n/regional';
import { entryOf } from '../../i18n/i18n';
import { PagedLog } from '../integrations';
import { useTimeZone } from '../people';
import { usePeople } from '../people/directory';
import { useClock } from '../people/preferences';
import { zoned } from '../../ui/when';
import { grantKey } from './grants';
import type { Invocation } from './queries';

const tones = {
  answered: 'ok',
  delivered: 'ok',
  failed: 'danger',
  refused: 'danger',
  agentUnreachable: 'danger',
  timedOut: 'warn',
  stopped: 'neutral',
} as const;

/**
 * A log of agents' invocations, newest first, by ids and never text
 * (docs/explanation/agents.md, "The invocation log"): how each ended, the agent, who asked
 * (absent once forgotten, or another's in an owner's log), the trigger,
 * the grant, the hops and where an outside agent sent it. Older pages load
 * as the end comes into view.
 */
export function InvocationLog({
  label,
  log,
  showAgent,
}: {
  label: string;
  log: UseInfiniteQueryResult<InfiniteData<{ items: Invocation[] }>>;
  showAgent: boolean;
}) {
  const { t } = useTranslation();
  return (
    <PagedLog
      label={label}
      log={log}
      empty={{ title: t('invocations.log.none'), body: t('invocations.log.noneBody') }}
      entry={(i) => <InvocationEntry invocation={i} showAgent={showAgent} />}
    />
  );
}

function InvocationEntry({
  invocation: i,
  showAgent,
}: {
  invocation: Invocation;
  showAgent: boolean;
}) {
  const { t, i18n } = useTranslation();
  const people = usePeople();
  const zone = useTimeZone();
  const clock = useClock();
  const when = new Date(i.createdAt).toLocaleString(regional(i18n.language), {
    ...zoned(zone),
    ...clock,
    dateStyle: 'short',
    timeStyle: 'medium',
  });
  const grant = t(grantKey(i.grant)) + (i.documents ? t('invocations.grant.documents') : '');
  const facts = [
    showAgent ? people(i.agentId).displayName : '',
    i.askerId ? t('invocations.log.askedBy', { name: people(i.askerId).displayName }) : '',
    t(`invocations.trigger.${i.trigger}`),
    t('invocations.log.reads', { grant }),
    t('invocations.log.hops', { count: i.hops }),
    i.host ? t('invocations.log.host', { host: i.host }) : '',
  ].filter((f) => f !== '');
  return (
    <Entry>
      <StatusPill tone={i.outcome ? (entryOf(tones, i.outcome) ?? 'neutral') : 'warn'}>
        {t(`invocations.outcome.${i.outcome ?? 'open'}`)}
      </StatusPill>
      <EntryDetail>{facts.join(' · ')}</EntryDetail>
      <EntryEnd>
        <time dateTime={i.createdAt}>{when}</time>
      </EntryEnd>
    </Entry>
  );
}
