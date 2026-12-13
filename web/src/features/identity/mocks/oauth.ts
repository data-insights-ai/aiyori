// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { problem, signInAgain } from '../../../mocks/problem';
import { connectTool } from './apiKeys';
import { mockSignedInRecently } from './identity';

type OAuthRequest = components['schemas']['OAuthRequest'];
type OwnerAccessRequest = components['schemas']['OwnerAccessRequest'];
type OAuthClient = components['schemas']['OAuthClient'];
type OAuthGrant = components['schemas']['OAuthGrantSummary'];
type OAuthApproval = components['schemas']['OAuthApproval'];

/** The request a tool opened, which `pnpm dev:mock` shows at
 * /connect/0193a5d0-0000-7000-a300-000000000001, and which /connect?…
 * with client_id desk opens. */
export const mockOAuthRequestId = '0193a5d0-0000-7000-a300-000000000001';

const standingNeedsFresh = signInAgain('a standing yes needs a sign-in within the last 10 minutes');

const client: OAuthRequest['client'] = {
  id: '0193a5d0-0000-7000-a300-0000000000c1',
  name: 'Desk Assistant',
  provenHost: 'desk.example.org',
  confirmed: false,
  source: 'dynamic',
};

const initial = (): OAuthRequest => ({
  id: mockOAuthRequestId,
  client,
  redirectUri: 'https://desk.example.org/back',
  scopes: ['chat:read', 'chat:write'],
  refused: ['identity:admin-read'],
  granted: state.grants.map((g) => ({ ...g })),
  mayConsent: true,
  ownerReading: true,
  expiresAt: '2026-11-27T09:10:00Z',
});

const registered = (): OAuthClient[] => [
  {
    id: '0193a5d0-0000-7000-a300-0000000000d1',
    name: 'Team Desk',
    redirectUris: ['https://desk.example.org/back'],
    confidential: true,
    createdAt: '2026-11-20T09:00:00Z',
  },
];

const state = {
  requests: [] as OAuthRequest[],
  ownerAccess: [] as OwnerAccessRequest[],
  clients: registered(),
  // The person's grants for the desk client, which a new request lists.
  grants: [] as OAuthGrant[],
};
state.requests = [initial()];

/** Starts the mock over, with the owner-access requests given waiting. */
export function resetOAuthMock(waiting: OwnerAccessRequest[] = []) {
  state.grants = [];
  state.requests = [initial()];
  state.ownerAccess = waiting;
  state.clients = registered();
}

function grantOf(
  { key, account }: ReturnType<typeof connectTool>,
  approval: OAuthApproval,
): OAuthGrant {
  return {
    keyId: key.id,
    serviceAccountId: account,
    scopes: key.scopes,
    expiresAt: key.expiresAt,
    messageIsYes: approval.messageIsYes ?? false,
  };
}

/** A step-up: the scopes are added, the message's yes kept unless given. */
function widen(g: OAuthGrant, approval: OAuthApproval) {
  g.scopes = [...new Set([...g.scopes, ...approval.scopes])].sort();
  g.messageIsYes = approval.messageIsYes ?? g.messageIsYes;
}

const back = (query: string) => ({ redirectTo: `https://desk.example.org/back?${query}` });
const gone = () => problem(404, 'the request is unknown, used or over');

export const oauthHandlers = (signedIn: () => { id: string }) => [
  // The authorization endpoint's query: client_id desk opens the request,
  // an unknown redirect_uri cannot go back, anything else goes back with
  // an error.
  http.post('/oauth-requests', async ({ request, response }) => {
    const query = new URLSearchParams((await request.json()).query);
    if (query.get('client_id') !== 'desk') return response(200).json({ refused: 'client' });
    if (query.get('redirect_uri') !== 'https://desk.example.org/back')
      return response(200).json({ refused: 'redirect' });
    if (query.get('code_challenge_method') !== 'S256')
      return response(200).json(back('error=invalid_request&state=st'));
    const r = { ...initial(), id: crypto.randomUUID() };
    state.requests.push(r);
    return response(200).json({ request: r });
  }),
  http.get('/oauth-requests/{requestId}', ({ params, response }) => {
    const r = state.requests.find((q) => q.id === params.requestId);
    return r ? response(200).json(r) : response('default').json(gone(), { status: 404 });
  }),
  http.post('/oauth-requests/{requestId}/approval', async ({ params, request, response }) => {
    const r = state.requests.find((q) => q.id === params.requestId);
    if (!r) return response('default').json(gone(), { status: 404 });
    const approval: OAuthApproval = await request.json();
    const there = state.grants.find((g) => g.serviceAccountId === approval.serviceAccountId);
    if (there && (approval.channels || approval.expiresAt))
      return response('default').json(problem(400, 'the grant there is keeps its own'), {
        status: 400,
      });
    if (there) widen(there, approval);
    else state.grants.push(grantOf(connectTool(signedIn().id, r.client, approval), approval));
    state.requests = state.requests.filter((q) => q !== r);
    return response(200).json(back('code=mockcode&state=st'));
  }),
  http.post('/oauth-requests/{requestId}/refusal', ({ params, response }) => {
    if (!state.requests.some((q) => q.id === params.requestId))
      return response('default').json(gone(), { status: 404 });
    state.requests = state.requests.filter((q) => q.id !== params.requestId);
    return response(200).json(back('error=access_denied&state=st'));
  }),
  http.get('/owner-access-requests', ({ response }) =>
    response(200).json({ items: state.ownerAccess.filter((a) => a.state === 'waiting') }),
  ),
  http.post(
    '/owner-access-requests/{requestId}/decision',
    async ({ params, request, response }) => {
      const a = state.ownerAccess.find((x) => x.id === params.requestId);
      if (!a) return response('default').json(gone(), { status: 404 });
      if (a.state !== 'waiting')
        return response('default').json(problem(409, 'decided'), { status: 409 });
      const { decision } = await request.json();
      if (decision === 'standing' && !mockSignedInRecently())
        return response('default').json(standingNeedsFresh, { status: 403 });
      a.state = decision === 'refused' ? 'refused' : 'granted';
      if (decision !== 'refused') a.until = '2026-11-27T10:00:00Z';
      return response(200).json(a);
    },
  ),
  http.delete('/service-accounts/{userId}/api-keys/{keyId}/owner-access', ({ response }) =>
    response(204).empty(),
  ),
  http.get('/oauth-clients', ({ response }) => response(200).json({ items: state.clients })),
  http.post('/oauth-clients', async ({ request, response }) => {
    const body = await request.json();
    const client: OAuthClient = {
      id: crypto.randomUUID(),
      name: body.name,
      redirectUris: body.redirectUris,
      confidential: body.confidential ?? false,
      createdAt: '2026-11-27T09:00:00Z',
    };
    state.clients.push(client);
    return response(201).json({
      client,
      ...(client.confidential ? { clientSecret: 'aiyori_ocs_mock' } : {}),
    });
  }),
  http.delete('/oauth-clients/{clientId}', ({ params, response }) => {
    state.clients = state.clients.filter((c) => c.id !== params.clientId);
    return response(204).empty();
  }),
];
