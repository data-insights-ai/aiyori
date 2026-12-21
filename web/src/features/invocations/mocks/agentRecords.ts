// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { keysetPage } from '../../../mocks/keyset';
import { problem } from '../../../mocks/problem';
import {
  mockAssistant,
  mockCreateHosted,
  mockSetHostedDisabled,
  mockUpdateHosted,
} from '../../assistant/mocks/assistants';
import { mockHostedCapabilities } from '../../assistant/mocks/capabilities';
import {
  mockCreateExternal,
  mockRenameExternal,
  mockSetExternalDisabled,
} from '../../identity/mocks/apiKeys';
import { mockAllAccounts, mockMe } from '../../identity/mocks/identity';
import { mockAgentHost } from './agents';

type Agent = components['schemas']['Agent'];
type User = components['schemas']['User'];

// The one collection of agents, as invocations owns it on the server: it
// lists every agent and creates, changes, disables and enables each
// through its runtime's own mock, the assistant mock's for a hosted one
// and identity's for one outside.

const state = {
  // The most agents a page of the list of every agent holds.
  agentPage: 50,
};

export function resetAgentRecords() {
  state.agentPage = 50;
}

/** Makes the list of every agent answer at most size agents a page. */
export function mockAgentPageSize(size: number) {
  state.agentPage = size;
}

const admin = () => mockMe().role === 'admin';
const wrongRuntime = () => problem(409, 'the agent runs elsewhere: wrongRuntime');

/** Every agent the signed-in account sees: an admin every agent; anyone
 * else the organization's hosted agents and their own. Hosted ones
 * first, each runtime by name. Workflows' and system accounts are no
 * agents. */
function visibleAgents(): Agent[] {
  const mine = mockMe().id;
  return mockAllAccounts()
    .filter(
      (u) =>
        u.kind === 'agent' &&
        (admin() || (u.ownerId === undefined ? u.runtime === 'hosted' : u.ownerId === mine)),
    )
    .map((u) => agentOf(u, mine));
}

/** An account as an agent: its runtime's addressing and default grant,
 * its log for an admin and its owner, a hosted one's settings. */
function agentOf(u: User, mine: string): Agent {
  const runtime = u.runtime ?? 'external';
  const hosted = runtime === 'hosted' ? mockAssistant(u.id) : undefined;
  return {
    id: u.id,
    displayName: u.displayName,
    ...(u.initials === undefined ? {} : { initials: u.initials }),
    ...(u.ownerId === undefined ? {} : { ownerId: u.ownerId }),
    disabled: u.disabled,
    runtime,
    ...(runtime === 'external'
      ? { askable: u.askable ?? false, ...(u.host ? { host: u.host } : {}) }
      : {}),
    addressing:
      runtime === 'hosted' ? ['membership', 'direct', 'mention'] : ['membership', 'mention'],
    grant: runtime === 'hosted' ? 'thread' : 'message',
    logVisible: admin() || (u.ownerId !== undefined && u.ownerId === mine),
    ...(hosted ? { hosted } : {}),
  };
}

/** The agent with id as the caller sees it, after a change. */
const found = (id: string) => visibleAgents().find((a) => a.id === id);

const notFound = () => problem(404);

export const agentRecordHandlers = [
  // As the server: a page at a time, the hosted agents first, by name.
  http.get('/agents', ({ query, response }) => {
    const order = (a: Agent) => (a.runtime === 'hosted' ? '0' : '1') + a.displayName.toLowerCase();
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
  http.post('/agents', async ({ request, response }) => {
    const body = await request.json();
    if (body.runtime === 'hosted') {
      const created = body.hosted && mockCreateHosted(body.displayName, body.owner, body.hosted);
      const agent = created && found(created.id);
      return agent
        ? response(201).json(agent)
        : response('default').json(problem(422), { status: 422 });
    }
    if (body.hosted) return response('default').json(wrongRuntime(), { status: 409 });
    const created = mockCreateExternal(mockMe(), body);
    if ('status' in created)
      return response('default').json(problem(created.status, created.detail), {
        status: created.status,
      });
    const agent = found(created.id);
    return agent
      ? response(201).json(agent)
      : response('default').json(notFound(), { status: 404 });
  }),
  http.get('/agents/{agentId}', ({ params, response }) => {
    const agent = found(params.agentId);
    return agent
      ? response(200).json(agent)
      : response('default').json(notFound(), { status: 404 });
  }),
  http.patch('/agents/{agentId}', async ({ params, request, response }) => {
    const body = await request.json();
    const agent = found(params.agentId);
    if (!agent) return response('default').json(notFound(), { status: 404 });
    if (agent.runtime === 'external') {
      if (body.hosted) return response('default').json(wrongRuntime(), { status: 409 });
      if (body.displayName !== undefined) mockRenameExternal(agent.id, body.displayName);
    } else {
      const change = {
        ...body.hosted,
        ...(body.displayName === undefined ? {} : { displayName: body.displayName }),
      };
      const changed = mockUpdateHosted(agent.id, change);
      if (typeof changed === 'number')
        return response('default').json(problem(changed), { status: changed });
    }
    return response(200).json(found(agent.id) ?? agent);
  }),
  ...(['disable', 'enable'] as const).map((action) =>
    http.post(`/agents/{agentId}/${action}`, ({ params, response }) => {
      const agent = found(params.agentId);
      if (!agent) return response('default').json(notFound(), { status: 404 });
      const disabled = action === 'disable';
      if (agent.runtime === 'hosted') mockSetHostedDisabled(agent.id, disabled);
      else if (!disabled && !admin())
        return response('default').json(problem(403), { status: 403 });
      else mockSetExternalDisabled(agent.id, disabled);
      return response(200).json(found(agent.id) ?? agent);
    }),
  ),
  http.get('/agents/{agentId}/capabilities', ({ params, query, response }) => {
    const agent = found(params.agentId);
    if (!agent) return response('default').json(notFound(), { status: 404 });
    if (agent.runtime === 'hosted') {
      const hosted = mockHostedCapabilities(agent.id, query.get('channelId') ?? undefined);
      return hosted
        ? response(200).json({ runtime: 'hosted', hosted })
        : response('default').json(notFound(), { status: 404 });
    }
    return response(200).json({
      runtime: 'external',
      external: {
        askable: agent.askable ?? false,
        ...(agent.grant ? { grant: agent.grant } : {}),
        documents: false,
        ...(agent.askable ? { host: mockAgentHost } : {}),
        posts: ['message', 'reaction', 'proposal'],
      },
    });
  }),
];
