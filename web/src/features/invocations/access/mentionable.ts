// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { MentionAgents } from '../../slots';
import { useChannelAgentAccess } from '../queries';

/**
 * Which agents that are no member the mention list offers (ADR 0040,
 * mention without membership), as the server admits them: none in an
 * encrypted conversation or while the workspace's or the conversation's
 * switch is off; an outside agent only once it can be asked (askable),
 * a person's only where that person is a member; a hosted agent in a
 * channel. A hosted agent in a direct conversation is chat's own rule; a
 * guest is offered none (chat). Workflows' and system accounts are no
 * agents and never offered.
 */
export const mentionAgents: MentionAgents = function useMentionable(channel) {
  const open = channel?.encrypted === false;
  const access = useChannelAgentAccess(channel?.id ?? '', open).data;
  return (agent, members) => {
    if (!channel || !open || !access) return false;
    if (!access.mentionWithoutMembership || access.switchedOff) return false;
    if (agent.kind !== 'agent') return false;
    if (agent.runtime === 'external')
      return agent.askable === true && (agent.ownerId === undefined || members.has(agent.ownerId));
    return agent.runtime === 'hosted' && channel.kind !== 'direct';
  };
};
