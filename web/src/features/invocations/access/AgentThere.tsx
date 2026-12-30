// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Notice, NoticeAction, NoticeText, NoticeTitle } from '@data-insights-ai/ui';
import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { type Channel, useChannel } from '../../chat';
import { manages, useAddMembers } from '../../chat/channels';
import { useMe } from '../../identity';
import { type Person, usePersonLookup } from '../../people/directory';
import { useSetPolicy } from '../queries';
import { admitsOutside, useConversation } from './conversation';
import './access.css';

/**
 * What keeps an agent from answering in a channel, or from reading more
 * than the question there, for someone who has it asked there by `asker`
 * (a workflow's step, for whom the workflow acts), with what they can do
 * about it: add it, or let it read the thread. Nothing where all is well,
 * or where the caller does not read the channel.
 */
export function AgentThere({
  agentId,
  channelId,
  asker,
}: {
  agentId: string;
  channelId: string;
  asker: string | undefined;
}) {
  const channel = useChannel(channelId).data;
  const agent = usePersonLookup()(agentId);
  if (!channel || !agent || channel.kind === 'direct') return null;
  return <There key={`${channelId} ${agentId}`} channel={channel} agent={agent} asker={asker} />;
}

type Trouble = 'notMember' | 'ownerNotMember' | 'assistantsOff' | 'readsQuestion';

/** Why an agent that is no member is not one: a person's agent that runs
 * outside joins only a channel its person is in. */
function absence(agent: Person, members: ReadonlySet<string>): Trouble {
  const { runtime, ownerId } = agent;
  return runtime === 'external' && ownerId !== undefined && !members.has(ownerId)
    ? 'ownerNotMember'
    : 'notMember';
}

/** What is wrong, undefined for nothing, and the documents the agent may
 * read by its grant now, which another grant keeps. */
function useTrouble(channel: Channel, agent: Person, asker: string | undefined) {
  const { access, members } = useConversation(channel);
  const policy = access.data?.policies.find((p) => p.agentId === agent.id);
  const trouble = (): Trouble | undefined => {
    if (members.size === 0) return undefined; // not read yet
    if (members.has(agent.id))
      return agent.runtime !== 'external' && channel.agentMode === 'off'
        ? 'assistantsOff'
        : undefined;
    const absent = absence(agent, members);
    if (agent.runtime !== 'external' || channel.encrypted) return absent;
    if (!access.data) return undefined;
    if (!admitsOutside(access.data, agent, members, asker)) return absent;
    return policy?.grant === 'thread' || policy?.grant === 'conversation'
      ? undefined
      : 'readsQuestion';
  };
  return { trouble: trouble(), documents: policy?.documents ?? false };
}

function There({
  channel,
  agent,
  asker,
}: {
  channel: Channel;
  agent: Person;
  asker: string | undefined;
}) {
  const { t } = useTranslation();
  const admin = useMe().data?.role === 'admin';
  const line = useRef<HTMLDivElement>(null);
  const [done, setDone] = useState<'added' | 'reads'>();
  const add = useAddMembers(channel.id);
  const set = useSetPolicy(channel.id);
  const { trouble, documents } = useTrouble(channel, agent, asker);
  const names = { name: agent.displayName, place: `#${channel.name ?? ''}` };
  const shown = trouble ?? done;
  const joins = !channel.archived && (channel.role !== undefined || admin);
  // The button goes with what it put right: its line takes the focus.
  const now = (what: 'added' | 'reads') => () => {
    setDone(what);
    line.current?.focus();
  };
  return (
    <div role="status" ref={line} tabIndex={-1}>
      {shown && (
        <Notice variant="line" tone={trouble ? 'warn' : 'ok'} className="agent-there">
          <NoticeText>
            <NoticeTitle>{t(`invocations.there.${shown}`, names)}</NoticeTitle>
            <ErrorText error={add.error ?? set.error} />
          </NoticeText>
          <NoticeAction>
            {trouble === 'readsQuestion' && manages(channel, admin) && (
              <Button
                size="sm"
                variant="secondary"
                loading={set.isPending}
                onClick={() => {
                  set.mutate(
                    { agentId: agent.id, grant: 'thread', documents },
                    { onSuccess: now('reads') },
                  );
                }}
              >
                {t('invocations.there.letRead', names)}
              </Button>
            )}
            {(trouble === 'notMember' || trouble === 'readsQuestion') && joins && (
              <Button
                size="sm"
                variant="secondary"
                loading={add.isPending}
                onClick={() => {
                  add.mutate({ userIds: [agent.id], groupIds: [] }, { onSuccess: now('added') });
                }}
              >
                {t('invocations.there.add', names)}
              </Button>
            )}
          </NoticeAction>
        </Notice>
      )}
    </div>
  );
}
