// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  Entry,
  EntryDetail,
  EntryEnd,
  EntryList,
  Panel,
  Stack,
} from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { type Person, usePeople } from '../../people/directory';
import { type ChannelAgentAccess, useConsent } from '../queries';
import { AgentPicker } from './AgentPicker';

/**
 * The yeses of a direct or group conversation (docs/explanation/agents.md, "In a direct or
 * group conversation"): each outside agent someone said yes to, who said
 * yes and who has not, and the reader's own yes to give or withdraw. An
 * agent reads more than the asking message only once every person here
 * said yes; one who joins later has not, until they do.
 */
export function DirectConsents({
  channelId,
  access,
  people: here,
  me,
}: {
  channelId: string;
  access: ChannelAgentAccess;
  /** The people of the conversation. */
  people: readonly string[];
  me: string;
}) {
  const { t } = useTranslation();
  const id = useId();
  const consent = useConsent(channelId);
  const [agent, setAgent] = useState<Person>();
  const agents = [...new Set(access.consents.map((c) => c.agentId))];
  return (
    <Panel title={t('invocations.access.consentsTitle')} heading={3}>
      <Stack>
        <p className="hint">{t('invocations.access.consentsIntro')}</p>
        {agents.length > 0 && (
          <EntryList label={t('invocations.access.consentsTitle')}>
            {agents.map((agentId) => (
              <AgentConsents
                key={agentId}
                agentId={agentId}
                yes={access.consents.filter((c) => c.agentId === agentId).map((c) => c.memberId)}
                here={here}
                me={me}
                consent={consent}
              />
            ))}
          </EntryList>
        )}
        <form
          onSubmit={(event) => {
            event.preventDefault();
            if (!agent) return;
            consent.mutate(
              { agentId: agent.id, yes: true },
              {
                onSuccess: () => {
                  setAgent(undefined);
                },
              },
            );
          }}
        >
          <Stack>
            <AgentPicker
              id={`${id}-agent`}
              label={t('invocations.access.yesTo')}
              hint={t('invocations.access.yesToHint')}
              value={agent?.id}
              onChange={setAgent}
              keep={(p) => p.runtime === 'external' && !here.includes(p.id)}
            />
            <div>
              <Button type="submit" disabled={!agent} loading={consent.isPending}>
                {t('invocations.access.yes')}
              </Button>
            </div>
          </Stack>
        </form>
        <ErrorText error={consent.error} />
      </Stack>
    </Panel>
  );
}

/** One agent's yeses: who said yes, who has not, and the reader's own. */
function AgentConsents({
  agentId,
  yes,
  here,
  me,
  consent,
}: {
  agentId: string;
  yes: readonly string[];
  here: readonly string[];
  me: string;
  consent: ReturnType<typeof useConsent>;
}) {
  const { t } = useTranslation();
  const people = usePeople();
  const names = (ids: readonly string[]) => ids.map((p) => people(p).displayName).join(', ');
  const not = here.filter((p) => !yes.includes(p));
  const name = people(agentId).displayName;
  const mine = yes.includes(me);
  return (
    <Entry>
      {name}
      <EntryDetail>
        {[
          t('invocations.access.saidYes', { names: names(yes) }),
          not.length > 0
            ? t('invocations.access.notYet', { names: names(not) })
            : t('invocations.access.everyone'),
        ].join(' · ')}
      </EntryDetail>
      <EntryEnd>
        <Button
          variant="secondary"
          aria-label={t(mine ? 'invocations.access.withdrawFor' : 'invocations.access.yesFor', {
            name,
          })}
          loading={consent.isPending && consent.variables.agentId === agentId}
          onClick={() => {
            consent.mutate({ agentId, yes: !mine });
          }}
        >
          {t(mine ? 'invocations.access.withdraw' : 'invocations.access.yes')}
        </Button>
      </EntryEnd>
    </Entry>
  );
}
