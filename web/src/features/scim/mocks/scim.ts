// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { me } from '../../chat/mocks/chatState';
import { http } from '../../../mocks/http';
import { mockRealtime } from '../../../mocks/realtime';
import { serviceAccounts } from '../../identity/mocks/apiKeys';
import { mockAccounts, mockAllAccounts, mockManage } from '../../identity/mocks/identity';
import { mockSignOnProviders } from '../../identity/mocks/signOn';
import { problem } from '../../../mocks/problem';

type Connection = components['schemas']['ScimConnection'];

// The connections as the server keeps them (docs/explanation/provisioning.md): one per sign-on
// provider, made from an admin's session, its token shown once. The mock
// starts with none; the provider never calls it.
let connections: Connection[] = [];
let tokens = 0;

/** Starts without connections; tests call it. */
export function resetScimMock() {
  connections = [];
  tokens = 0;
}

const admin = () => mockAccounts()[0]?.role === 'admin';
const endpoint = () => `${window.location.origin}/api/v1/scim/v2`;
const yearAhead = () => new Date(Date.now() + 365 * 24 * 3600 * 1000).toISOString();
const token = () => {
  tokens += 1;
  return `aiyori_scim_mock_${String(tokens)}`;
};
const forbidden = () => problem(403);

export const scimHandlers = [
  http.get('/scim/connections', ({ response }) => {
    if (!admin()) return response('default').json(forbidden(), { status: 403 });
    return response(200).json({ items: connections });
  }),
  http.post('/scim/connections', async ({ request, response }) => {
    if (!admin()) return response('default').json(forbidden(), { status: 403 });
    const { providerId } = await request.json();
    const provider = mockSignOnProviders().find((p) => p.id === providerId);
    if (!provider) return response('default').json(problem(404), { status: 404 });
    if (connections.some((c) => c.providerId === providerId))
      return response('default').json(problem(409, 'providerId: it has a connection'), {
        status: 409,
      });
    const account = {
      id: crypto.randomUUID(),
      kind: 'system' as const,
      displayName: `SCIM: ${provider.name}`,
      role: 'member' as const,
      createdAt: new Date().toISOString(),
      disabled: false,
      scimConnection: { providerId, providerName: provider.name },
    };
    serviceAccounts().push(account);
    const c: Connection = {
      providerId,
      providerName: provider.name,
      accountId: account.id,
      endpoint: endpoint(),
      createdAt: new Date().toISOString(),
      tokenExpiresAt: yearAhead(),
    };
    connections.push(c);
    mockRealtime.emit(`user:${me()}`, { type: 'sign_on.changed' });
    return response(201).json({ connection: c, token: token() });
  }),
  http.post('/scim/connections/{providerId}/token', ({ params, response }) => {
    const c = connections.find((x) => x.providerId === params.providerId);
    if (!c) return response('default').json(problem(404), { status: 404 });
    c.tokenExpiresAt = yearAhead();
    return response(200).json({ connection: c, token: token() });
  }),
  http.delete('/scim/connections/{providerId}', ({ params, response }) => {
    if (!connections.some((c) => c.providerId === params.providerId))
      return response('default').json(problem(404), { status: 404 });
    const gone = connections.find((c) => c.providerId === params.providerId);
    const account = serviceAccounts().find((a) => a.id === gone?.accountId);
    if (account) account.disabled = true;
    connections = connections.filter((c) => c !== gone);
    mockRealtime.emit(`user:${me()}`, { type: 'sign_on.changed' });
    return response(204).empty();
  }),
  http.post('/scim/connections/{providerId}/adoptions', async ({ params, request, response }) => {
    const c = connections.find((x) => x.providerId === params.providerId);
    const { userId } = await request.json();
    const user = mockAllAccounts().find((u) => u.id === userId);
    if (!c || !user) return response('default').json(problem(404), { status: 404 });
    if (user.role === 'admin' || user.role === 'compliance')
      return response('default').json(problem(409, 'userId: an admin or a compliance account'), {
        status: 409,
      });
    if (user.managedBy)
      return response('default').json(problem(409, 'userId: managed already'), { status: 409 });
    mockManage(user.id, c.providerName);
    return response(200).json({ ...user, managedBy: c.providerName });
  }),
];
