// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMe } from '../../identity';
import type { MentionAgents } from '../../slots';
import { useChannelAgentAccess } from '../queries';

/**
 * Which agents that are no member the mention list offers (ADR 0040,
 * mention without membership), as the server admits them: none in an
 * encrypted conversation or while the workspace's or the conversation's
 * switch is off; an outside agent only once it can be asked (askable),
 * a person's only where that person is a member, and only to that person
 * unless they let members of their conversations ask it (askers); a
 * hosted agent in a channel. An agent left out by its owner's choice is
 * simply not offered. A hosted agent in a direct conversation is chat's
 * own rule; a guest is offered none (chat). Workflows' and system
 * accounts are no agents and never offered.
 */
export const mentionAgents: MentionAgents = function useMentionable(channel) {
  const open = channel?.encrypted === false;
  const access = useChannelAgentAccess(channel?.id ?? '', open).data;
  const me = useMe().data?.id;
  return (agent, members) => {
    if (!channel || !open || !access) return false;
    if (!access.mentionWithoutMembership || access.switchedOff) return false;
    if (agent.kind !== 'agent') return false;
    if (agent.runtime === 'external') {
      if (agent.askable !== true) return false;
      if (agent.ownerId === undefined) return true;
      return members.has(agent.ownerId) && (agent.askers === 'members' || agent.ownerId === me);
    }
    return agent.runtime === 'hosted' && channel.kind !== 'direct';
  };
};
