// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import type { RealtimeEvent } from '../../../realtime/contract';
import { http } from '../../../mocks/http';
import { mockRealtime } from '../../../mocks/realtime';
import { handOver, sessionKey, takeHandover, type SessionHandover } from '../../../mocks/nextLoad';
import { importSkillMock } from '../../assistant/mocks/skills';
import { problem } from '../../../mocks/problem';
import { appHandlers, isAppOf, noteAppOf, resetAppsMock } from './apps';
import { accountFor, googleConnection, googleServer } from './google';

type Server = components['schemas']['ConnectorServer'];
type Connector = components['schemas']['Connector'];
type Connection = components['schemas']['ConnectorConnection'];
type Side = components['schemas']['ConnectionSide'];

// Connectors in memory, for `pnpm dev:mock` and the tests. The caller is
// the identity mock's admin, Ada. Signing in skips the authorization
// server: the mock sends the browser straight to the callback page with a
// code, as a server that agreed would. That is a page load, which starts
// the mocks from the seed, so the session and the pending sign-in cross to
// it through `nextLoad.ts`, as the server would keep them.
const ada = '0193a5d0-0000-7000-8000-000000000001';
const at = '2026-11-20T09:00:00Z';
const issuer = 'https://auth.example';

interface Pending {
  serverId: string;
  side: Side;
  ownerId?: string;
  // A built-in connector's: what to ask for, of which account, and the
  // page to go back to.
  accesses?: string[];
  account?: string;
  appId?: string;
  returnTo?: string;
}

const pendingKey = 'connectorSignIn';

const state = {
  servers: [] as Server[],
  connectors: [] as Connector[],
  connections: [] as Connection[],
  pending: new Map<string, Pending>(),
  next: 1,
};

const server = (id: string, name: string, title: string, auth: Server['auth']): Server => ({
  id: `0193a5d0-0000-7000-8000-0000000004${id}`,
  name,
  title,
  description: '',
  url: `https://${name}.example/mcp`,
  kind: 'mcp',
  auth,
  scopes: [],
  accesses: [],
  channelsUseOrganization: false,
  enabled: true,
  ownApps: false,
  createdBy: ada,
  createdAt: at,
});

/** Starts over with Google, a drive that signs in and offers skills, an
 * open wiki that offers none, and an outside travel agent that takes a
 * credential. Ada's Google accounts stay unless everything goes:
 * they are hers, and a test connects them before it renders, which
 * resets the identity mock. */
export function resetConnectorMock(everything = false) {
  const google = googleServer(ada, at);
  if (everything) {
    state.next = 1;
    resetAppsMock();
  }
  state.servers = [
    google,
    server('a1', 'drive', 'Drive', 'oauth'),
    server('a2', 'wiki', 'Wiki', 'none'),
    {
      ...server('a3', 'travel', 'Travel', 'token'),
      kind: 'a2a',
      url: 'https://travel.example',
    },
  ];
  state.connectors = [];
  state.connections = everything ? [] : state.connections.filter((c) => c.serverId === google.id);
  state.pending.clear();
}
resetConnectorMock();

/** Picks up the sign-in the last page started. The identity mock calls it
 * on load, after its resets, which clear the pending sign-ins. */
export function takeConnectorSignIn() {
  const left = takeHandover(pendingKey) as [string, Pending] | undefined;
  if (left) state.pending.set(...left);
}

const notFound = () => problem(404);
const nextId = (prefix: string) =>
  `0193a5d0-0000-7000-8000-0000000${prefix}${String(state.next++).padStart(3, '0')}`;

/** Tells Ada, who manages everything in the mock. */
function changed(event: RealtimeEvent) {
  mockRealtime.emit(`user:${ada}`, event);
}

/** An import runs at once: the drive brings one skill, the wiki none. */
function runImport(c: Connector): Connector {
  const s = state.servers.find((x) => x.id === c.serverId);
  const done = new Date().toISOString();
  if (s?.name !== 'drive')
    return {
      ...c,
      importState: 'failed',
      importProblem: 'noSkills',
      importCount: 0,
      importedAt: done,
    };
  importSkillMock({ scope: c.scope, ownerId: c.ownerId }, c.id, `${s.name}-guide`);
  return { ...c, importState: 'done', importCount: 1, importedAt: done };
}

const catalogHandlers = [
  http.get('/connector-servers', ({ response }) => response(200).json({ items: state.servers })),
  http.post('/connector-servers', async ({ request, response }) => {
    const body = await request.json();
    if (body.kind === 'builtin') return response('default').json(problem(422), { status: 422 });
    if (state.servers.some((s) => s.name === body.name))
      return response('default').json(problem(409), { status: 409 });
    const created: Server = {
      ...server('', body.name, body.title, body.auth),
      kind: body.kind ?? 'mcp',
      id: nextId('5'),
      url: body.url,
      description: body.description ?? '',
      scopes: body.scopes ?? [],
      channelsUseOrganization: body.channelsUseOrganization ?? false,
      ...(body.clientId ? { clientId: body.clientId } : {}),
    };
    state.servers.push(created);
    mockRealtime.emit('public-channels', {
      type: 'connector_server.updated',
      serverId: created.id,
    });
    return response(201).json(created);
  }),
  http.patch('/connector-servers/{serverId}', async ({ params, request, response }) => {
    const found = state.servers.find((s) => s.id === params.serverId);
    if (!found) return response('default').json(notFound(), { status: 404 });
    const body = await request.json();
    if (body.channelsUseOrganization !== undefined)
      found.channelsUseOrganization = body.channelsUseOrganization;
    if (body.enabled !== undefined || body.ownApps !== undefined) {
      if (found.kind !== 'builtin') return response('default').json(problem(422), { status: 422 });
      found.enabled = body.enabled ?? found.enabled;
      found.ownApps = body.ownApps ?? found.ownApps;
    }
    mockRealtime.emit('public-channels', { type: 'connector_server.updated', serverId: found.id });
    return response(200).json(found);
  }),
  http.delete('/connector-servers/{serverId}', ({ params, response }) => {
    const found = state.servers.find((s) => s.id === params.serverId);
    if (!found) return response('default').json(notFound(), { status: 404 });
    if (found.kind === 'builtin') return response('default').json(problem(422), { status: 422 });
    state.servers = state.servers.filter((s) => s.id !== params.serverId);
    state.connectors = state.connectors.filter((c) => c.serverId !== params.serverId);
    state.connections = state.connections.filter((c) => c.serverId !== params.serverId);
    mockRealtime.emit('public-channels', {
      type: 'connector_server.updated',
      serverId: params.serverId,
    });
    return response(204).empty();
  }),
];

const bindingHandlers = [
  http.get('/connectors', ({ query, response }) => {
    const ownerId = query.get('ownerId');
    const items = state.connectors.filter(
      (c) => c.scope === query.get('scope') && (ownerId === null || c.ownerId === ownerId),
    );
    return response(200).json({ items });
  }),
  http.post('/connectors', async ({ request, response }) => {
    const body = await request.json();
    const ownerId = body.scope === 'person' ? ada : body.ownerId;
    if (
      state.connectors.some(
        (c) => c.serverId === body.serverId && c.scope === body.scope && c.ownerId === ownerId,
      )
    )
      return response('default').json(problem(409), { status: 409 });
    const created: Connector = {
      id: nextId('6'),
      serverId: body.serverId,
      scope: body.scope,
      ...(ownerId ? { ownerId } : {}),
      importCount: 0,
      createdBy: ada,
      createdAt: new Date().toISOString(),
    };
    state.connectors.push(created);
    changed({ type: 'connector.updated', connectorId: created.id });
    return response(201).json(created);
  }),
  http.get('/connectors/{connectorId}', ({ params, response }) => {
    const c = state.connectors.find((x) => x.id === params.connectorId);
    if (!c) return response('default').json(notFound(), { status: 404 });
    return response(200).json(c);
  }),
  http.delete('/connectors/{connectorId}', ({ params, response }) => {
    if (!state.connectors.some((c) => c.id === params.connectorId))
      return response('default').json(notFound(), { status: 404 });
    state.connectors = state.connectors.filter((c) => c.id !== params.connectorId);
    changed({ type: 'connector.updated', connectorId: params.connectorId });
    return response(204).empty();
  }),
  http.post('/connectors/{connectorId}/skill-import', ({ params, response }) => {
    const i = state.connectors.findIndex((c) => c.id === params.connectorId);
    const c = state.connectors[i];
    if (!c) return response('default').json(notFound(), { status: 404 });
    const imported = runImport(c);
    state.connectors[i] = imported;
    changed({ type: 'connector.updated', connectorId: c.id });
    return response(202).json(imported);
  }),
];

/** Whose connection a request makes: a person's is the caller's own. */
function pendingOf(body: Pending): Pending {
  const ownerId = body.side === 'person' ? ada : body.ownerId;
  const made: Pending = { ...body };
  delete made.ownerId;
  return { ...made, ...(ownerId ? { ownerId } : {}) };
}

/** Ada's Google connection after a sign-in, in place of the one to the
 * same account. */
function connectGoogle(pending: Pending): Connection {
  const mine = state.connections.filter((c) => c.serverId === pending.serverId);
  const account = accountFor(pending.account, mine);
  const before = mine.find((c) => c.account === account);
  state.connections = state.connections.filter((c) => c !== before);
  const made = googleConnection(
    {
      id: nextId('7'),
      serverId: pending.serverId,
      side: 'person',
      ownerId: ada,
      account,
      app: pending.appId ? 'own' : 'organization',
      issuer: 'https://accounts.google.com',
      connectedBy: ada,
      connectedAt: new Date().toISOString(),
    },
    before,
    pending.accesses ?? [],
  );
  state.connections.push(made);
  noteAppOf(made.id, pending.appId);
  changed({ type: 'connector_connection.updated', connectionId: made.id });
  return made;
}

/** Ada's Google accounts while Google is on, for the meetings mock. */
export function mockGoogleAccounts(): Connection[] {
  const google = state.servers.find((s) => s.kind === 'builtin' && s.enabled);
  return google ? state.connections.filter((c) => c.serverId === google.id) : [];
}

/** Stores side's connection in place of the one it had, and tells Ada. */
function connect(pending: Pending, by: string, scopes: string): Connection {
  state.connections = state.connections.filter(
    (c) =>
      !(
        c.serverId === pending.serverId &&
        c.side === pending.side &&
        c.ownerId === pending.ownerId &&
        c.account === ''
      ),
  );
  const made: Connection = {
    id: nextId('7'),
    ...pending,
    account: '',
    app: 'organization',
    accesses: [],
    issuer: by,
    scopes,
    connectedBy: ada,
    connectedAt: new Date().toISOString(),
  };
  state.connections.push(made);
  changed({ type: 'connector_connection.updated', connectionId: made.id });
  return made;
}

const connectionHandlers = [
  http.get('/connector-connections', ({ query, response }) => {
    const side = query.get('side');
    const ownerId = side === 'person' ? ada : query.get('ownerId');
    const items = state.connections.filter(
      (c) => c.side === side && (ownerId === null || c.ownerId === ownerId),
    );
    return response(200).json({ items });
  }),
  http.post('/connector-connections/sign-in', async ({ request, response }) => {
    const pending = pendingOf(await request.json());
    if (pending.appId && !isAppOf(pending.appId, pending.serverId))
      return response('default').json(problem(422), { status: 422 });
    // Random, as the server's: a counter starts over on the next load.
    const s = `mock-${crypto.randomUUID()}`;
    state.pending.set(s, pending);
    handOver(pendingKey, [s, pending]);
    handOver(sessionKey, { signedIn: true } satisfies SessionHandover);
    const url = `${window.location.origin}/connectors/callback?state=${s}&code=mock&iss=${encodeURIComponent(issuer)}`;
    return response(200).json({ url });
  }),
  http.post('/connector-connections/sign-in/finish', async ({ request, response }) => {
    const body = await request.json();
    const pending = state.pending.get(body.state);
    state.pending.delete(body.state);
    const builtin = state.servers.find((s) => s.id === pending?.serverId)?.kind === 'builtin';
    if (!pending || !body.code || (!builtin && body.iss !== issuer))
      return response(422).json({ ...problem(422), reason: 'signIn' });
    if (builtin)
      return response(200).json({
        connection: connectGoogle(pending),
        ...(pending.returnTo ? { returnTo: pending.returnTo } : {}),
      });
    return response(200).json({ connection: connect(pending, issuer, 'files.read') });
  }),
  http.post('/connector-connections/token', async ({ request, response }) => {
    const { token, ...body } = await request.json();
    const pending = pendingOf(body);
    const found = state.servers.find((s) => s.id === pending.serverId);
    if (found?.auth !== 'token' || !token.trim())
      return response('default').json(problem(422), { status: 422 });
    return response(200).json(connect(pending, '', ''));
  }),
  http.patch('/connector-connections/{connectionId}', async ({ params, request, response }) => {
    const found = state.connections.find((c) => c.id === params.connectionId);
    if (!found) return response('default').json(notFound(), { status: 404 });
    const { accesses } = await request.json();
    if (!found.granted || accesses.some((a) => !found.granted?.includes(a)))
      return response('default').json(problem(422), { status: 422 });
    found.accesses = [...new Set(accesses)].sort();
    changed({ type: 'connector_connection.updated', connectionId: found.id });
    return response(200).json(found);
  }),
  http.delete('/connector-connections/{connectionId}', ({ params, response }) => {
    if (!state.connections.some((c) => c.id === params.connectionId))
      return response('default').json(notFound(), { status: 404 });
    state.connections = state.connections.filter((c) => c.id !== params.connectionId);
    changed({ type: 'connector_connection.updated', connectionId: params.connectionId });
    return response(204).empty();
  }),
  http.get('/connector-client', ({ response }) =>
    response(200).json({
      client_id: `${window.location.origin}/api/v1/connector-client`,
      client_name: 'Aiyori',
      redirect_uris: [`${window.location.origin}/connectors/callback`],
      token_endpoint_auth_method: 'none',
    }),
  ),
];

export const connectorHandlers = [
  ...catalogHandlers,
  ...bindingHandlers,
  ...connectionHandlers,
  ...appHandlers(mockGoogleAccounts, (id) => state.servers.some((s) => s.id === id && s.ownApps)),
];

/** Connects a Google account of Ada's with accesses, as a finished
 * sign-in would; for the tests. */
export function mockConnectGoogle(accesses: string[], account?: string): Connection {
  const google = state.servers.find((s) => s.kind === 'builtin');
  if (!google) throw new Error('no Google in the mock catalog');
  return connectGoogle({
    serverId: google.id,
    side: 'person',
    accesses,
    ...(account ? { account } : {}),
  });
}

/** Turns Google off or on for everyone, as an admin; for the tests. */
export function mockEnableGoogle(enabled: boolean) {
  const google = state.servers.find((s) => s.kind === 'builtin');
  if (google) google.enabled = enabled;
}

/** The sign-ins started and not finished, for the tests. */
export const mockPendingSignIns = (): Pending[] => [...state.pending.values()];

/** The catalog, its bindings and the connections, for the capabilities mock. */
export const mockCatalog = () => state;
