// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { problem } from '../../../mocks/problem';
import { mockRealtime } from '../../../mocks/realtime';
import { state as chat } from '../../chat/mocks/chatState';
import { addSystem } from '../../chat/mocks/systemMessages';
import { mockAccounts, mockAllAccounts } from '../../identity/mocks/identity';
import { keysetPage } from '../../../mocks/keyset';
import { envelopes, mockRuntimeChanged, resetEnvelopes } from './agents';

type Policy = components['schemas']['AgentPolicy'];
type Consent = components['schemas']['AgentConsent'];
type Invocation = components['schemas']['ExportedInvocation'];
type Agent = components['schemas']['Agent'];
type User = components['schemas']['User'];

// What agents that are no member may do, as the server keeps it: the
// workspace's switch (off by default), each conversation's switch, a
// channel's grants and the yeses of a direct conversation, the hosts each
// person was told, the owners' opt-ins and the log. The mock does not
// check who owns a channel or an agent; an admin is the first account.

/** The host every outside agent of the mock sends to. */
export const mockAgentHost = 'agent.example';

const state = {
  workspace: false,
  off: new Set<string>(),
  policies: new Map<string, Policy[]>(),
  consents: new Map<string, Consent[]>(),
  notices: new Map<string, string>(),
  envelopes,
  log: [] as Invocation[],
  // The most agents a page of the list of every agent holds.
  agentPage: 50,
};

/** Starts the mock with the workspace's switch off, the seeded agent
 * opted in and nothing else kept. */
export function resetInvocationsMock() {
  state.workspace = false;
  state.off.clear();
  state.policies.clear();
  state.consents.clear();
  state.notices.clear();
  resetEnvelopes();
  state.log = [];
  state.agentPage = 50;
}

/** Makes the list of every agent answer at most size agents a page. */
export function mockAgentPageSize(size: number) {
  state.agentPage = size;
}

/** Turns the workspace's switch, as an admin would. */
export function mockMentionWithoutMembership(on: boolean) {
  state.workspace = on;
}
resetInvocationsMock();

/** Logs an invocation, as a mention of an agent would. */
export function mockInvocation(invocation: Invocation) {
  state.log.unshift(invocation);
}

const me = () => mockAccounts()[0];
const admin = () => me()?.role === 'admin';
const forbidden = () => problem(403);

const access = (channelId: string): components['schemas']['ChannelAgentAccess'] => ({
  mentionWithoutMembership: state.workspace,
  switchedOff: state.off.has(channelId),
  policies: state.policies.get(channelId) ?? [],
  consents: state.consents.get(channelId) ?? [],
});

const page = (items: Invocation[]) => ({ items });

/** The workspace's switch and the caps at their defaults. */
const settings = (): components['schemas']['AgentWorkspaceSettings'] => ({
  mentionWithoutMembership: state.workspace,
  invocationsPerAskerPerHour: 30,
  invocationsPerChannelPerHour: 60,
});

/** The ten busiest of the counted invocations of the last hour, by key,
 * most first, as the server counts them against the caps. */
function busiest(key: (i: Invocation) => string | undefined): components['schemas']['HourlyUse'][] {
  const since = Date.now() - 3_600_000;
  const counts = new Map<string, number>();
  for (const i of state.log) {
    const id = key(i);
    if (!id || Date.parse(i.createdAt) <= since || uncapped.includes(i.trigger)) continue;
    counts.set(id, (counts.get(id) ?? 0) + 1);
  }
  return [...counts]
    .map(([id, used]) => ({ id, used }))
    .sort((a, b) => b.used - a.used || a.id.localeCompare(b.id))
    .slice(0, 10);
}

const uncapped: string[] = ['membership', 'outgoingWebhook', 'command'];

/** Tells the conversation's readers its rules changed, as the server's
 * agent_access.changed does. */
function changed(channelId: string) {
  mockRealtime.emit(`channel:${channelId}`, { type: 'agent_access.changed', channelId });
}

/** The line a channel's grant posts, and the channel.updated beside it. */
function grantLine(channelId: string, agentId: string, grant: string) {
  addSystem(channelId, me()?.id ?? '', { kind: 'agentGrant', userId: agentId, to: grant });
  mockRealtime.emit(`channel:${channelId}`, { type: 'channel.updated', channelId });
}

/** Every agent the signed-in account sees, as listAgents composes the
 * old lists: an admin every assistant and service account; anyone else
 * the organization's assistants and their own agents. Assistants first,
 * each kind by name. */
function visibleAgents(): Agent[] {
  const mine = me()?.id;
  const kinds: User['kind'][] = ['assistant', 'service'];
  return mockAllAccounts()
    .filter(
      (u) =>
        kinds.includes(u.kind) &&
        (admin() || (u.ownerId === undefined ? u.kind === 'assistant' : u.ownerId === mine)),
    )
    .sort(
      (a, b) =>
        kinds.indexOf(a.kind) - kinds.indexOf(b.kind) || a.displayName.localeCompare(b.displayName),
    )
    .map((u) => agentOf(u, mine));
}

/** An account as an agent: its runtime's addressing and default grant,
 * its log for an admin and its owner. */
function agentOf(u: User, mine: string | undefined): Agent {
  const runtime = u.runtime ?? 'none';
  const ways: Record<Agent['runtime'], Agent['addressing']> = {
    hosted: ['membership', 'direct', 'mention'],
    external: ['membership', 'mention'],
    none: ['membership'],
  };
  const grants: Record<Agent['runtime'], Agent['grant']> = {
    hosted: 'thread',
    external: 'message',
    none: undefined,
  };
  const grant = grants[runtime];
  return {
    id: u.id,
    kind: u.kind,
    displayName: u.displayName,
    ...(u.initials === undefined ? {} : { initials: u.initials }),
    ...(u.ownerId === undefined ? {} : { ownerId: u.ownerId }),
    disabled: u.disabled,
    runtime,
    addressing: ways[runtime],
    ...(grant === undefined ? {} : { grant }),
    logVisible: admin() || (u.ownerId !== undefined && u.ownerId === mine),
  };
}

/** What the server refuses of a conversation: an encrypted one admits no
 * agent that is no member (409), a direct or group one decides by yeses
 * and a channel by its owners' grants (409 for the other operation). */
function refusal(channelId: string, wants: 'channel' | 'direct' | 'either') {
  const c = chat.channels.find((x) => x.id === channelId);
  if (!c) return problem(404);
  if (c.encrypted)
    return problem(409, 'an encrypted conversation admits no agent that is no member');
  const direct = c.kind === 'direct';
  if ((wants === 'channel' && direct) || (wants === 'direct' && !direct)) return problem(409);
  return undefined;
}

export const invocationsHandlers = [
  http.get('/agent-settings', ({ response }) => response(200).json(settings())),
  http.put('/agent-settings', async ({ request, response }) => {
    if (!admin()) return response('default').json(forbidden(), { status: 403 });
    state.workspace = (await request.json()).mentionWithoutMembership;
    mockRealtime.emit('directory', { type: 'agent_settings.changed' });
    return response(200).json(settings());
  }),
  http.get('/agent-invocation-use', ({ response }) => {
    if (!admin()) return response('default').json(forbidden(), { status: 403 });
    const { invocationsPerAskerPerHour, invocationsPerChannelPerHour } = settings();
    return response(200).json({
      invocationsPerAskerPerHour,
      invocationsPerChannelPerHour,
      askers: busiest((i) => i.askerId),
      channels: busiest((i) => i.channelId),
    });
  }),
  http.get('/agent-invocations', ({ query, response }) => {
    if (!admin()) return response('default').json(forbidden(), { status: 403 });
    const agent = query.get('agentId');
    const channel = query.get('channelId');
    return response(200).json(
      page(
        state.log.filter(
          (i) => (!agent || i.agentId === agent) && (!channel || i.channelId === channel),
        ),
      ),
    );
  }),
  // As the server: a page at a time, the assistants first, by name.
  http.get('/agents', ({ query, response }) => {
    const order = (a: Agent) => (a.kind === 'assistant' ? '0' : '1') + a.displayName.toLowerCase();
    const asked = Number(query.get('limit') ?? state.agentPage) || state.agentPage;
    const limited = {
      get: (name: 'cursor' | 'limit') =>
        name === 'limit' ? String(Math.min(asked, state.agentPage)) : query.get(name),
    };
    const page = keysetPage(visibleAgents(), order, limited, { list: 'agents' });
    return page
      ? response(200).json(page)
      : response('default').json(problem(422), { status: 422 });
  }),
  http.get('/agents/{agentId}', ({ params, response }) => {
    const agent = visibleAgents().find((a) => a.id === params.agentId);
    return agent
      ? response(200).json(agent)
      : response('default').json(problem(404), { status: 404 });
  }),
  http.get('/agents/{agentId}/invocations', ({ params, response }) =>
    response(200).json(page(state.log.filter((i) => i.agentId === params.agentId))),
  ),
  http.get('/agents/{agentId}/notice', ({ params, response }) => {
    const shown = state.notices.get(params.agentId);
    return response(200).json({
      agentId: params.agentId,
      host: mockAgentHost,
      due: shown !== mockAgentHost,
      ...(shown ? { shownHost: shown } : {}),
    });
  }),
  http.put('/agents/{agentId}/notice', async ({ params, request, response }) => {
    const { host } = await request.json();
    if (host !== mockAgentHost)
      return response('default').json(problem(409, 'host: the agent sends to another host now'), {
        status: 409,
      });
    state.notices.set(params.agentId, host);
    return response(200).json({ agentId: params.agentId, host, shownHost: host, due: false });
  }),
  http.get('/agents/{agentId}/envelope', ({ params, response }) => {
    const e = state.envelopes.get(params.agentId);
    if (!e) return response('default').json(problem(404), { status: 404 });
    return response(200).json(e);
  }),
  http.put('/agents/{agentId}/envelope', async ({ params, request, response }) => {
    const { version } = await request.json();
    if (version !== 1)
      return response('default').json(problem(422, "version: 1 is the envelope's version"), {
        status: 422,
      });
    const e = { agentId: params.agentId, version, optedInAt: new Date().toISOString() };
    state.envelopes.set(params.agentId, e);
    mockRuntimeChanged(params.agentId);
    return response(200).json(e);
  }),
  http.delete('/agents/{agentId}/envelope', ({ params, response }) => {
    // As the server: without an opt-in it still ends what is open, and
    // tells no one.
    if (state.envelopes.delete(params.agentId)) mockRuntimeChanged(params.agentId);
    return response(204).empty();
  }),
  http.get('/channels/{channelId}/agent-access', ({ params, response }) => {
    const refused = refusal(params.channelId, 'either');
    if (refused) return response('default').json(refused, { status: refused.status });
    return response(200).json(access(params.channelId));
  }),
  http.put('/channels/{channelId}/agent-switch', async ({ params, request, response }) => {
    const refused = refusal(params.channelId, 'either');
    if (refused) return response('default').json(refused, { status: refused.status });
    if ((await request.json()).off) state.off.add(params.channelId);
    else state.off.delete(params.channelId);
    changed(params.channelId);
    return response(200).json(access(params.channelId));
  }),
  http.put(
    '/channels/{channelId}/agent-policies/{agentId}',
    async ({ params, request, response }) => {
      const refused = refusal(params.channelId, 'channel');
      if (refused) return response('default').json(refused, { status: refused.status });
      const body = await request.json();
      const policy = {
        agentId: params.agentId,
        grant: body.grant,
        documents: body.documents,
        setAt: new Date().toISOString(),
      };
      const others = (state.policies.get(params.channelId) ?? []).filter(
        (p) => p.agentId !== params.agentId,
      );
      state.policies.set(params.channelId, [...others, policy]);
      changed(params.channelId);
      grantLine(
        params.channelId,
        params.agentId,
        body.documents ? `${body.grant}+documents` : body.grant,
      );
      return response(200).json(policy);
    },
  ),
  http.delete('/channels/{channelId}/agent-policies/{agentId}', ({ params, response }) => {
    const all = state.policies.get(params.channelId) ?? [];
    const kept = all.filter((p) => p.agentId !== params.agentId);
    if (kept.length === all.length) return response(204).empty();
    state.policies.set(params.channelId, kept);
    changed(params.channelId);
    grantLine(params.channelId, params.agentId, '');
    return response(204).empty();
  }),
  http.put('/channels/{channelId}/agent-consents/{agentId}', ({ params, response }) => {
    const refused = refusal(params.channelId, 'direct');
    if (refused) return response('default').json(refused, { status: refused.status });
    const memberId = me()?.id ?? '';
    const all = state.consents.get(params.channelId) ?? [];
    const had = all.find((c) => c.agentId === params.agentId && c.memberId === memberId);
    const yes = had ?? { agentId: params.agentId, memberId, saidAt: new Date().toISOString() };
    if (!had) state.consents.set(params.channelId, [...all, yes]);
    changed(params.channelId);
    return response(200).json(yes);
  }),
  http.delete('/channels/{channelId}/agent-consents/{agentId}', ({ params, response }) => {
    const memberId = me()?.id ?? '';
    const all = state.consents.get(params.channelId) ?? [];
    const kept = all.filter((c) => !(c.agentId === params.agentId && c.memberId === memberId));
    if (kept.length === all.length) return response(204).empty();
    state.consents.set(params.channelId, kept);
    changed(params.channelId);
    return response(204).empty();
  }),
];
