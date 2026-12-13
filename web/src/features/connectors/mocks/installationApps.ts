// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { mockRealtime } from '../../../mocks/realtime';
import { problem } from '../../../mocks/problem';
import { mockAccounts } from '../../identity/mocks/identity';
import { mockCatalog } from './connectors';

type InstallationApp = components['schemas']['ConnectorInstallationApp'];

// The installation's OAuth app of each built-in connector, as the server
// keeps it: Google's set up, never its secret. Removing it disconnects
// the accounts connected with it.

const ada = '0193a5d0-0000-7000-8000-000000000001';

const state = { apps: new Map<string, InstallationApp>() };

const app = (serverId: string, clientId: string): InstallationApp => ({
  serverId,
  clientId,
  updatedBy: ada,
  updatedAt: new Date().toISOString(),
});

const googleId = () => mockCatalog().servers.find((s) => s.kind === 'builtin')?.id ?? '';

/** Starts over with Google's client set up. */
export function resetInstallationApps() {
  state.apps = new Map([[googleId(), app(googleId(), 'mock.apps.googleusercontent.com')]]);
}
resetInstallationApps();

/** Sets up Google's client, or removes it; for the tests. */
export function mockGoogleClient(clientId: string | undefined) {
  if (clientId) state.apps.set(googleId(), app(googleId(), clientId));
  else state.apps.delete(googleId());
}

const isAdmin = () => mockAccounts()[0]?.role === 'admin';

function changed(serverId: string) {
  mockRealtime.emit('public-channels', { type: 'connector_server.updated', serverId });
}

export const installationAppHandlers = [
  http.get('/connector-servers/{serverId}/installation-app', ({ params, response }) => {
    if (!isAdmin()) return response('default').json(problem(403), { status: 403 });
    const found = state.apps.get(params.serverId);
    if (!found) return response('default').json(problem(404), { status: 404 });
    return response(200).json(found);
  }),
  http.put(
    '/connector-servers/{serverId}/installation-app',
    async ({ params, request, response }) => {
      if (!isAdmin()) return response('default').json(problem(403), { status: 403 });
      const body = await request.json();
      const builtin = mockCatalog().servers.some(
        (s) => s.id === params.serverId && s.kind === 'builtin',
      );
      if (!builtin || !body.clientId.trim() || !body.clientSecret.trim())
        return response('default').json(problem(422), { status: 422 });
      const set = app(params.serverId, body.clientId.trim());
      state.apps.set(params.serverId, set);
      changed(params.serverId);
      return response(200).json(set);
    },
  ),
  http.delete('/connector-servers/{serverId}/installation-app', ({ params, response }) => {
    if (!isAdmin()) return response('default').json(problem(403), { status: 403 });
    if (!state.apps.delete(params.serverId))
      return response('default').json(problem(404), { status: 404 });
    const catalog = mockCatalog();
    catalog.connections = catalog.connections.filter(
      (c) => c.serverId !== params.serverId || c.app !== 'organization',
    );
    changed(params.serverId);
    return response(204).empty();
  }),
];

/** Whether Google's client is set up, which /meet needs. */
export const hasGoogleClient = () => state.apps.has(googleId());
