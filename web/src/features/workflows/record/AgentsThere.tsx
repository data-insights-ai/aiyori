// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { AgentThere } from '../../invocations/access';
import type { Workflow } from '../queries';

/** The agents a workflow's steps ask, each with the channel it is asked
 * in, once; a step at any depth, and none whose channel only a run knows. */
export function askedAgents(w: Workflow): { agentId: string; channelId: string }[] {
  const found = new Map<string, { agentId: string; channelId: string }>();
  const walk = (node: unknown) => {
    if (Array.isArray(node)) node.forEach(walk);
    if (node === null || typeof node !== 'object' || Array.isArray(node)) return;
    const { kind, agentId, place = w.channelId } = node as Record<string, unknown>;
    if (kind === 'agent' && typeof agentId === 'string' && typeof place === 'string') {
      if (agentId && place && !place.startsWith('{{'))
        found.set(`${agentId} ${place}`, { agentId, channelId: place });
    }
    Object.values(node).forEach(walk);
  };
  walk(w.definition.steps);
  return [...found.values()];
}

/** For a workflow that paused because an agent could not answer: which
 * one, where, and what the reader can do about it. */
export function AgentsThere({ workflow }: { workflow: Workflow }) {
  if (workflow.pausedReason !== 'agentNotMember' && workflow.pausedReason !== 'assistantsOff')
    return null;
  return (
    <>
      {askedAgents(workflow).map((a) => (
        <AgentThere key={`${a.agentId} ${a.channelId}`} {...a} asker={workflow.ownerId} />
      ))}
    </>
  );
}
