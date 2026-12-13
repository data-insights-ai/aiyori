// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { me, state as chat } from '../../chat/mocks/chatState';
import { http } from '../../../mocks/http';
import { mockRealtime } from '../../../mocks/realtime';
import { problem } from '../../../mocks/problem';

type Rule = components['schemas']['AssistantEventRule'];

// The channels' event rules, in memory. Every reader lists a channel's
// rules; the mock's caller manages them, as an admin would. Firing them
// is the server's: the mock answers no event.

const state = { rules: [] as Rule[] };

/** Starts over without rules. */
export function resetEventRuleMock() {
  state.rules = [];
}

function told(rule: Rule) {
  mockRealtime.emit(`channel:${rule.channelId}`, {
    type: 'event_rule.updated',
    ruleId: rule.id,
    ownerId: rule.channelId,
  });
}

const readable = (channelId: string) =>
  chat.channels.some((c) => c.id === channelId && c.kind === 'public') ||
  (chat.members.get(channelId)?.has(me()) ?? false);

export const eventRuleHandlers = [
  http.get('/assistant-event-rules', ({ query, response }) => {
    const channelId = query.get('channelId');
    if (!readable(channelId)) return response('default').json(problem(404), { status: 404 });
    return response(200).json({ items: state.rules.filter((r) => r.channelId === channelId) });
  }),
  http.post('/assistant-event-rules', async ({ request, response }) => {
    const b = await request.json();
    if (state.rules.some((r) => r.channelId === b.channelId && r.name === b.name))
      return response('default').json(problem(409), { status: 409 });
    const now = new Date().toISOString();
    const rule: Rule = {
      id: crypto.randomUUID(),
      channelId: b.channelId,
      assistantId: b.assistantId,
      name: b.name,
      kind: b.kind,
      words: b.words ?? [],
      ...(b.pattern ? { pattern: b.pattern } : {}),
      ...(b.senderId ? { senderId: b.senderId } : {}),
      ...(b.instruction ? { instruction: b.instruction } : {}),
      ...(b.afterMinutes ? { afterMinutes: b.afterMinutes } : {}),
      paused: b.paused ?? false,
      manageable: true,
      createdBy: me(),
      createdAt: now,
      updatedAt: now,
    };
    state.rules.push(rule);
    told(rule);
    return response(201).json(rule);
  }),
  http.patch('/assistant-event-rules/{eventRuleId}', async ({ params, request, response }) => {
    const i = state.rules.findIndex((r) => r.id === params.eventRuleId);
    const old = state.rules[i];
    if (!old) return response('default').json(problem(404), { status: 404 });
    const { version, ...change } = await request.json();
    if (version !== old.updatedAt) return response('default').json(problem(409), { status: 409 });
    const rule: Rule = { ...old, ...change, updatedAt: new Date(Date.now() + 1).toISOString() };
    state.rules[i] = rule;
    told(rule);
    return response(200).json(rule);
  }),
  http.delete('/assistant-event-rules/{eventRuleId}', ({ params, response }) => {
    const rule = state.rules.find((r) => r.id === params.eventRuleId);
    if (!rule) return response('default').json(problem(404), { status: 404 });
    state.rules = state.rules.filter((r) => r !== rule);
    told(rule);
    return response(204).empty();
  }),
];
