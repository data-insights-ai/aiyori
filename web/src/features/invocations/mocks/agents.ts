// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { mockRealtime } from '../../../mocks/realtime';

type User = components['schemas']['User'];
type Envelope = components['schemas']['AgentEnvelope'];

// The owners' opt-ins and the seeded outside agent, apart from the
// handlers so identity's mock lists the agent and derives runtimes
// without importing chat's mock through them.

/** The organization's outside agent the mock seeds, opted in. */
export const researchAgent: User = {
  id: '0193a5d0-0000-7000-a200-000000000001',
  kind: 'service',
  runtime: 'external',
  displayName: 'Research agent',
  role: 'member',
  createdAt: '2026-11-01T09:00:00Z',
  disabled: false,
};

/** Each agent's opt-in to the invocation envelope. */
export const envelopes = new Map<string, Envelope>();

/** Starts with the seeded agent opted in and no other. */
export function resetEnvelopes() {
  envelopes.clear();
  envelopes.set(researchAgent.id, {
    agentId: researchAgent.id,
    version: 1,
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

/** An agent's runtime as the server derives it: an assistant's hosted, a
 * service account's external once its owner opted in (the mock does not
 * ask for its webhook) and none otherwise; a person has none. */
export function mockRuntimeOf(u: User): Pick<User, 'runtime'> {
  if (u.kind === 'assistant') return { runtime: 'hosted' };
  if (u.kind !== 'service') return {};
  return { runtime: envelopes.has(u.id) ? 'external' : 'none' };
}
