// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { mockRealtime } from '../../../mocks/realtime';

type User = components['schemas']['User'];
type Envelope = components['schemas']['AgentEnvelope'];

/** The host every outside agent of the mock sends to. */
export const mockAgentHost = 'agent.example';

// The owners' opt-ins and the seeded outside agent, apart from the
// handlers so identity's mock lists the agent and derives runtimes
// without importing chat's mock through them.

/** The organization's outside agent the mock seeds, opted in. */
export const researchAgent: User = {
  id: '0193a5d0-0000-7000-a200-000000000001',
  kind: 'agent',
  runtime: 'external',
  displayName: 'Research agent',
  role: 'member',
  createdAt: '2026-11-01T09:00:00Z',
  disabled: false,
};

/** Each agent's opt-in to the invocation envelope. */
export const envelopes = new Map<string, Envelope>();

/** The host each agent's webhook sends to, which integrations' mock
 * keeps as the server derives it from the webhook. */
export const webhookHosts = new Map<string, string>();

/** Starts with the seeded agent opted in and with its webhook, and no
 * other. */
export function resetEnvelopes() {
  envelopes.clear();
  webhookHosts.clear();
  webhookHosts.set(researchAgent.id, mockAgentHost);
  envelopes.set(researchAgent.id, {
    agentId: researchAgent.id,
    version: 1,
    askers: 'everyone',
    optedInAt: '2026-11-01T09:00:00Z',
  });
}
resetEnvelopes();

/** The outside agents the mock seeds, for the directory. */
export function outsideAgents(): User[] {
  return [researchAgent];
}

/** Tells everyone signed in that the agent's runtime may have changed, as
 * the server's agent_runtime.changed does on an opt-in or opt-out and on
 * a webhook added or removed. */
export function mockRuntimeChanged(agentId: string) {
  mockRealtime.emit('directory', { type: 'agent_runtime.changed', userId: agentId });
}

/** An account's agent facts as the server derives them: an assistant's
 * runtime hosted; an outside agent's external, with the host its webhook
 * sends to, askable with that webhook and its owner's opt-in, by whom the
 * opt-in names; nothing for a person, a workflow's or a system account. */
export function mockRuntimeOf(u: User): Pick<User, 'runtime' | 'askable' | 'askers' | 'host'> {
  if (u.kind !== 'agent') return {};
  if (u.runtime === 'hosted') return { runtime: 'hosted' };
  const host = webhookHosts.get(u.id);
  const optIn = envelopes.get(u.id);
  const askable = host !== undefined && optIn !== undefined;
  return {
    runtime: 'external',
    askable,
    ...(askable ? { askers: optIn.askers } : {}),
    ...(host === undefined ? {} : { host }),
  };
}
