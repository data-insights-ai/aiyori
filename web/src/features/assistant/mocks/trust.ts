// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { id, me } from '../../chat/mocks/chatState';
import { http } from '../../../mocks/http';
import { mockRealtime } from '../../../mocks/realtime';
import { problem } from '../../../mocks/problem';

type Hook = components['schemas']['AssistantHook'];
type Policy = components['schemas']['AssistantTrustPolicy'];
type Always = NonNullable<components['schemas']['AssistantConfirmationDecision']['always']>;
type Confirmation = components['schemas']['AssistantConfirmation'];

// Always allow (docs/explanation/trust-rules.md) in memory: the organization's caps, the
// person's rules a confirmation creates, and a mail the mock assistant
// sends to an address the asker did not name.

const defaults = (): Policy => ({
  maxLevels: {},
  blanket: true,
  internalMailOnly: false,
  internalDomains: [],
  ruleDays: 0,
  callsPerHour: 30,
  externalPerHour: 20,
  unattended: false,
});

let policy = defaults();

/** Starts over with the default caps. */
export function resetTrustMock() {
  policy = defaults();
}

/** A mail to someone the asker named and someone they did not, which the
 * check stopped: the caller may allow it from now on. */
export const mailCall = {
  tool: 'my_mail_send',
  input: { to: ['ann@example.com', 'eve@partner.example'], subject: 'Quarterly numbers' },
  target: 'tools/my_mail_send',
  ask: {
    reason: 'judge' as const,
    judgeReason: 'The request named Ann only, not partner.example.',
    group: 'mail',
    levels: ['conversation' as const, 'target' as const, 'tool' as const, 'all' as const],
    destinations: [
      { kind: 'mail' as const, value: 'ann@example.com', known: true },
      { kind: 'mail' as const, value: 'eve@partner.example', known: false },
    ],
  },
};

/** The rule "always" makes of a confirmed call, as the server names it. */
export function alwaysRule(c: Confirmation, always: Always): Hook {
  const level = always.level;
  const what =
    level === 'all'
      ? 'every outbound tool'
      : level === 'target'
        ? (always.targets ?? []).join(', ')
        : c.tool;
  return {
    id: id(),
    scope: 'person',
    ownerId: me(),
    name: `always: ${what}`.slice(0, 80),
    action: 'trust',
    type: 'validation',
    phase: 'request',
    events: ['tools/call'],
    tools: level === 'all' ? [] : [c.tool],
    targets: level === 'target' ? (always.targets ?? []) : [],
    level,
    ...(level === 'conversation' ? { channelId: c.channelId } : {}),
    ...(always.unattended ? { unattended: true } : {}),
    ...(level === 'all' ? { expiresAt: new Date(Date.now() + 30 * 86_400_000).toISOString() } : {}),
    priority: 0,
    mode: 'active',
    createdBy: me(),
    createdAt: new Date().toISOString(),
  };
}

/** Whether always fits what c offers: a level of its ask, targets for
 * target only, all only while the organization allows it. */
export function alwaysFits(c: Confirmation, always: Always) {
  if (!c.ask?.levels.includes(always.level)) return false;
  if (always.level === 'all' && !policy.blanket) return false;
  if (always.unattended && (!policy.unattended || always.level !== 'target')) return false;
  return (always.level === 'target') === Boolean(always.targets?.length);
}

const fits = (p: Policy) =>
  [p.callsPerHour, p.externalPerHour].every((n) => n >= 1 && n <= 1000) &&
  p.ruleDays >= 0 &&
  p.ruleDays <= 3650 &&
  p.internalDomains.every((d) => /^[a-z0-9-]+(\.[a-z0-9-]+)+$/i.test(d)) &&
  (!p.internalMailOnly || p.internalDomains.length > 0);

export const trustHandlers = [
  http.get('/assistant-trust-policy', ({ response }) => response(200).json(policy)),
  // The mock's caller is an admin.
  http.put('/assistant-trust-policy', async ({ request, response }) => {
    const body = await request.json();
    if (!fits(body)) return response('default').json(problem(422), { status: 422 });
    policy = body;
    mockRealtime.emit(`user:${me()}`, { type: 'assistant_trust_policy.changed' });
    return response(200).json(policy);
  }),
];
