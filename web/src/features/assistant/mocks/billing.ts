// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { mockRealtime } from '../../../mocks/realtime';
import { problem } from '../../../mocks/problem';

type AiProvider = components['schemas']['AiProvider'];
type AiPersonLimit = components['schemas']['AiPersonLimit'];
type AiUsageRow = components['schemas']['AiUsageRow'];
type Policy = components['schemas']['AiBillingPolicy'];
type AiSearchModel = components['schemas']['AiSearchModel'];

// Billing in memory, for `pnpm dev:mock` and the tests. The caller is the
// identity mock's admin, Ada; keys are never kept, only their last four.
const ada = '0193a5d0-0000-7000-8000-000000000001';
const bob = '0193a5d0-0000-7000-8000-000000000002';
const providers = ['anthropic', 'openai'];

const state = {
  policy: 'organization' as Policy,
  keys: [] as AiProvider[],
  persons: [] as AiPersonLimit[],
  search: undefined as AiSearchModel | undefined,
  next: 1,
};

/** Starts over without keys or limits; resetAssistantMock calls it. */
export function resetBillingMock() {
  state.policy = 'organization';
  state.keys = [];
  state.persons = [];
  state.search = undefined;
  state.next = 1;
}

/** The search model as getAiSearch answers it: none while it is off. */
const searchSetting = () => (state.search ? { model: state.search } : {});

/** The providers some key is in place for, which listAssistantModels marks. */
/** The scopes whose keys may pay under each policy, as the server counts
 * them for the model list. */
const payingScopes: Record<Policy, AiProvider['scope'][]> = {
  organization: ['organization'],
  channel_and_user: ['channel', 'person'],
  mixed: ['organization', 'channel', 'person'],
};

export function keyedProviders(): Set<string> {
  const scopes = payingScopes[state.policy];
  return new Set(state.keys.filter((k) => scopes.includes(k.scope)).map((k) => k.provider));
}

const usage: Record<'person' | 'channel' | 'model', AiUsageRow[]> = {
  person: [
    { group: ada, runs: 12, inputTokens: 48000, outputTokens: 6100, costUsd: 0.2391 },
    { group: bob, runs: 3, inputTokens: 9100, outputTokens: 1200, costUsd: 0.0453 },
  ],
  channel: [
    {
      group: '0193a5d0-0000-7000-8000-0000000000c1',
      runs: 15,
      inputTokens: 57100,
      outputTokens: 7300,
      costUsd: 0.2844,
    },
    { group: 'evaluations', runs: 4, inputTokens: 1680, outputTokens: 320, costUsd: 0.0084 },
    { group: 'searches', runs: 9, inputTokens: 210, outputTokens: 0, costUsd: 0.0001 },
  ],
  model: [
    {
      group: 'claude-sonnet-5-5',
      provider: 'anthropic',
      runs: 15,
      inputTokens: 57100,
      outputTokens: 7300,
      costUsd: 0.2844,
    },
  ],
};

function find(id: string) {
  return state.keys.find((k) => k.id === id);
}

function limitsValid(
  body: { monthlyLimitUsd?: number; personLimitUsd?: number },
  scope: AiProvider['scope'],
) {
  return body.personLimitUsd === undefined || scope === 'organization';
}

/** Tells whoever manages the key, as the server does: the person for
 * theirs, the admin Ada and the channel for the others. */
function changed(key: AiProvider) {
  const event = { type: 'ai_key.updated', keyId: key.id };
  mockRealtime.emit(`user:${ada}`, event);
  if (key.scope === 'channel' && key.ownerId) mockRealtime.emit(`channel:${key.ownerId}`, event);
}

export const billingHandlers = [
  http.get('/ai-billing', ({ response }) => response(200).json({ policy: state.policy })),
  http.put('/ai-billing', async ({ request, response }) => {
    state.policy = (await request.json()).policy;
    mockRealtime.emit('directory', { type: 'billing.changed' });
    return response(200).json({ policy: state.policy });
  }),
  http.get('/ai-search', ({ response }) => response(200).json(searchSetting())),
  http.put('/ai-search', async ({ request, response }) => {
    state.search = (await request.json()).model;
    return response(200).json(searchSetting());
  }),
  http.get('/ai-providers', ({ query, response }) => {
    const scope = query.get('scope');
    const channelId = query.get('channelId');
    return response(200).json({
      items: state.keys.filter(
        (k) =>
          k.scope === scope &&
          (scope !== 'person' || k.ownerId === ada) &&
          (channelId === null || k.ownerId === channelId),
      ),
    });
  }),
  http.post('/ai-providers', async ({ request, response }) => {
    const body = await request.json();
    const ownerId = body.scope === 'person' ? ada : body.channelId;
    const secret = body.key;
    if (!providers.includes(body.provider) || secret.length < 8 || !limitsValid(body, body.scope))
      return response('default').json(problem(422), { status: 422 });
    if (
      state.keys.some(
        (k) => k.scope === body.scope && k.ownerId === ownerId && k.provider === body.provider,
      )
    )
      return response('default').json(problem(409), { status: 409 });
    const now = new Date().toISOString();
    const created: AiProvider = {
      id: `0193a5d0-0000-7000-8000-0000000002${String(state.next++).padStart(2, '0')}`,
      scope: body.scope,
      ...(ownerId === undefined ? {} : { ownerId }),
      provider: body.provider,
      last4: secret.slice(-4),
      ...(body.monthlyLimitUsd === undefined ? {} : { monthlyLimitUsd: body.monthlyLimitUsd }),
      ...(body.personLimitUsd === undefined ? {} : { personLimitUsd: body.personLimitUsd }),
      spentThisMonthUsd: 0,
      createdAt: now,
      updatedAt: now,
    };
    state.keys.push(created);
    changed(created);
    return response(201).json(created);
  }),
  http.delete('/ai-providers/{aiProviderId}', ({ params, response }) => {
    const key = find(params.aiProviderId);
    if (!key) return response('default').json(problem(404), { status: 404 });
    state.keys = state.keys.filter((k) => k !== key);
    changed(key);
    return response(204).empty();
  }),
  http.put('/ai-providers/{aiProviderId}/secret', async ({ params, request, response }) => {
    const key = find(params.aiProviderId);
    const secret = (await request.json()).key;
    if (!key) return response('default').json(problem(404), { status: 404 });
    if (secret.length < 8) return response('default').json(problem(422), { status: 422 });
    Object.assign(key, { last4: secret.slice(-4), updatedAt: new Date().toISOString() });
    changed(key);
    return response(200).json(key);
  }),
  http.put('/ai-providers/{aiProviderId}/limits', async ({ params, request, response }) => {
    const key = find(params.aiProviderId);
    const body = await request.json();
    if (!key) return response('default').json(problem(404), { status: 404 });
    if (!limitsValid(body, key.scope))
      return response('default').json(problem(422), { status: 422 });
    const next: AiProvider = {
      id: key.id,
      scope: key.scope,
      ...(key.ownerId === undefined ? {} : { ownerId: key.ownerId }),
      provider: key.provider,
      last4: key.last4,
      spentThisMonthUsd: key.spentThisMonthUsd,
      createdAt: key.createdAt,
      ...body,
      updatedAt: new Date().toISOString(),
    };
    state.keys = state.keys.map((k) => (k.id === key.id ? next : k));
    changed(next);
    return response(200).json(next);
  }),
  http.get('/ai-person-limits', ({ response }) => response(200).json({ items: state.persons })),
  http.put('/ai-person-limits/{userId}', async ({ params, request, response }) => {
    const limit: AiPersonLimit = {
      userId: params.userId,
      monthlyLimitUsd: (await request.json()).monthlyLimitUsd,
      updatedAt: new Date().toISOString(),
    };
    state.persons = [...state.persons.filter((l) => l.userId !== params.userId), limit];
    return response(200).json(limit);
  }),
  http.delete('/ai-person-limits/{userId}', ({ params, response }) => {
    if (!state.persons.some((l) => l.userId === params.userId))
      return response('default').json(problem(404), { status: 404 });
    state.persons = state.persons.filter((l) => l.userId !== params.userId);
    return response(204).empty();
  }),
  // The runs of the last hour: ada's and bob's of the seeded usage.
  http.get('/ai-run-use', ({ response }) =>
    response(200).json({
      runsPerPersonPerHour: 30,
      people: [
        { id: ada, used: 4 },
        { id: bob, used: 1 },
      ],
    }),
  ),
  http.get('/ai-usage', ({ query, response }) => {
    const by = query.get('by');
    return response(200).json({
      month: query.get('month') ?? new Date().toISOString().slice(0, 7),
      items: usage[by],
    });
  }),
];
