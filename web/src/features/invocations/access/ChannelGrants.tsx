// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  Checkbox,
  Entry,
  EntryDetail,
  EntryEnd,
  EntryList,
  Panel,
  Select,
  Stack,
} from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { type Person, usePeople } from '../../people/directory';
import { grantChoices, grantKey } from '../grants';
import { type ChannelAgentAccess, type InvocationGrant, useSetPolicy } from '../queries';
import { AgentPicker } from './AgentPicker';

/** A grant in words, with its documents. */
export function useGrantWords() {
  const { t } = useTranslation();
  return (g: { grant: string; documents: boolean }) =>
    t(grantKey(g.grant)) + (g.documents ? t('invocations.grant.documents') : '');
}

/**
 * What agents that are no member read in a channel (docs/explanation/agents.md, "In a
 * channel"): each grant its owners set, and for them a form to set or
 * remove one. Without one an outside agent reads the asking message and
 * an assistant the thread. Each change posts a line in the channel.
 */
export function ChannelGrants({
  channelId,
  access,
  may,
  members,
}: {
  channelId: string;
  access: ChannelAgentAccess;
  may: boolean;
  members: ReadonlySet<string>;
}) {
  const { t } = useTranslation();
  const people = usePeople();
  const words = useGrantWords();
  const set = useSetPolicy(channelId);
  return (
    <Panel title={t('invocations.access.grantsTitle')} heading={3}>
      <Stack>
        <p className="hint">{t('invocations.access.grantsIntro')}</p>
        {access.policies.length > 0 && (
          <EntryList label={t('invocations.access.grantsTitle')}>
            {access.policies.map((p) => {
              const name = people(p.agentId).displayName;
              return (
                <Entry key={p.agentId}>
                  {name}
                  <EntryDetail>{words(p)}</EntryDetail>
                  {may && (
                    <EntryEnd>
                      <Button
                        variant="secondary"
                        aria-label={t('invocations.access.resetFor', { name })}
                        loading={set.isPending && set.variables.agentId === p.agentId}
                        onClick={() => {
                          set.mutate({ agentId: p.agentId, grant: undefined, documents: false });
                        }}
                      >
                        {t('invocations.access.reset')}
                      </Button>
                    </EntryEnd>
                  )}
                </Entry>
              );
            })}
          </EntryList>
        )}
        {may && <GrantForm channelId={channelId} members={members} />}
        <ErrorText error={set.error} />
      </Stack>
    </Panel>
  );
}

/** Sets one agent's grant: the agent, what it reads, and its documents. */
function GrantForm({ channelId, members }: { channelId: string; members: ReadonlySet<string> }) {
  const { t } = useTranslation();
  const id = useId();
  const set = useSetPolicy(channelId);
  const [agent, setAgent] = useState<Person>();
  const [grant, setGrant] = useState<InvocationGrant>('message');
  const [documents, setDocuments] = useState(false);
  return (
    <form
      onSubmit={(event) => {
        event.preventDefault();
        if (!agent) return;
        set.mutate(
          { agentId: agent.id, grant, documents },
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
          label={t('invocations.access.agent')}
          hint={t('invocations.access.agentHint')}
          value={agent?.id}
          onChange={setAgent}
          keep={(p) => !members.has(p.id) && (p.runtime === 'external' || p.runtime === 'hosted')}
        />
        <Select
          id={`${id}-grant`}
          label={t('invocations.access.reads')}
          value={grant}
          onChange={(event) => {
            setGrant(event.target.value as InvocationGrant);
          }}
        >
          {grantChoices.map((g) => (
            <option key={g} value={g}>
              {t(grantKey(g))}
            </option>
          ))}
        </Select>
        <Checkbox
          id={`${id}-documents`}
          label={t('invocations.access.documents')}
          checked={documents}
          onChange={(event) => {
            setDocuments(event.target.checked);
          }}
        />
        <div>
          <Button type="submit" disabled={!agent} loading={set.isPending}>
            {t('invocations.access.setGrant')}
          </Button>
        </div>
        <ErrorText error={set.error} />
      </Stack>
    </form>
  );
}
