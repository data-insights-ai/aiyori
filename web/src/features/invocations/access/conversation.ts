// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type Channel, useMembers } from '../../chat';
import { type Person, usePersonLookup } from '../../people/directory';
import { readsMore } from '../grants';
import { type ChannelAgentAccess, useChannelAgentAccess } from '../queries';

/** A conversation as its agents' rules need it: its rules (none for an
 * encrypted one, which admits no agent that is no member), its members'
 * ids, and the people among them, whose yeses count. */
export function useConversation(channel: Channel) {
  const access = useChannelAgentAccess(channel.id, !channel.encrypted);
  const members = useMembers(channel.id);
  const personOf = usePersonLookup();
  const ids = new Set(members.data?.map((m) => m.userId));
  const people = [...ids].filter((id) => personOf(id)?.kind === 'person');
  return { access, members: ids, people };
}

/** The agents that read more than the asking message here, as the server
 * decides it (docs/explanation/agents.md, "Consent"): in a channel those whose owners' grant
 * says so, in a direct or group conversation those every person said yes
 * to; none while the workspace's or the conversation's switch is off. */
export function agentsReadingMore(
  channel: Channel,
  access: ChannelAgentAccess,
  people: readonly string[],
): string[] {
  if (!access.mentionWithoutMembership || access.switchedOff) return [];
  if (channel.kind !== 'direct') return access.policies.filter(readsMore).map((p) => p.agentId);
  const agents = [...new Set(access.consents.map((c) => c.agentId))];
  return agents.filter(
    (agent) =>
      people.length > 0 &&
      people.every((p) => access.consents.some((c) => c.agentId === agent && c.memberId === p)),
  );
}

/** Whether `asker` may ask an outside agent that is no member here, as the
 * server admits it: the switches are on, the agent can be asked at all
 * (askable), and a person's agent only where that person is a member, and
 * only for them unless they let members ask it (askers). An asker that is
 * no person (a workspace workflow's account) is undefined. */
export function admitsOutside(
  access: ChannelAgentAccess,
  agent: Person,
  members: ReadonlySet<string>,
  asker: string | undefined,
): boolean {
  if (!access.mentionWithoutMembership || access.switchedOff || agent.askable !== true)
    return false;
  if (agent.ownerId === undefined) return true;
  return members.has(agent.ownerId) && (agent.askers === 'members' || agent.ownerId === asker);
}
