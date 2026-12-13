// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { mockRealtime } from '../../../mocks/realtime';
import { problem } from '../../../mocks/problem';

type OwnApp = components['schemas']['ConnectorOwnApp'];
type Connection = components['schemas']['ConnectorConnection'];

// Ada's own Google apps, as the server keeps them: never a secret, and
// the accounts she connected with each.

const ada = '0193a5d0-0000-7000-8000-000000000001';

const state = {
  apps: [] as OwnApp[],
  /** The own app each connection signed in with, by the connection. */
  usedBy: new Map<string, string>(),
  next: 1,
};

/** Starts over without apps. */
export function resetAppsMock() {
  state.apps = [];
  state.usedBy.clear();
}

/** Notes the own app a connection signed in with; none for the
 * organization's. */
export function noteAppOf(connectionId: string, appId: string | undefined) {
  if (appId) state.usedBy.set(connectionId, appId);
  else state.usedBy.delete(connectionId);
}

/** Whether appId is one of Ada's apps for serverId. */
export const isAppOf = (appId: string, serverId: string) =>
  state.apps.some((a) => a.id === appId && a.serverId === serverId);

function changed(appId: string) {
  mockRealtime.emit(`user:${ada}`, { type: 'connector_app.updated', appId });
}

/** The apps' handlers; accountsOf lists Ada's Google connections. */
export function appHandlers(
  accountsOf: () => Connection[],
  ownAppsOn: (serverId: string) => boolean,
) {
  const shown = (a: OwnApp): OwnApp => ({
    ...a,
    accounts: accountsOf()
      .filter((c) => state.usedBy.get(c.id) === a.id)
      .map((c) => c.account),
  });
  return [
    http.get('/connector-apps', ({ response }) =>
      response(200).json({ items: state.apps.map(shown) }),
    ),
    http.post('/connector-apps', async ({ request, response }) => {
      const body = await request.json();
      if (!ownAppsOn(body.serverId))
        return response(422).json({ ...problem(422), reason: 'ownAppsOff' });
      if (state.apps.some((a) => a.clientId === body.clientId))
        return response(409).json(problem(409));
      const now = new Date().toISOString();
      const made: OwnApp = {
        id: `0193a5d0-0000-7000-8000-0000000a${String(state.next++).padStart(4, '0')}`,
        serverId: body.serverId,
        clientId: body.clientId.trim(),
        accounts: [],
        createdAt: now,
        updatedAt: now,
      };
      state.apps.push(made);
      changed(made.id);
      return response(201).json(made);
    }),
    http.patch('/connector-apps/{appId}', ({ params, response }) => {
      const found = state.apps.find((a) => a.id === params.appId);
      if (!found) return response('default').json(problem(404), { status: 404 });
      found.updatedAt = new Date().toISOString();
      changed(found.id);
      return response(200).json(shown(found));
    }),
    http.delete('/connector-apps/{appId}', ({ params, response }) => {
      const found = state.apps.find((a) => a.id === params.appId);
      if (!found) return response('default').json(problem(404), { status: 404 });
      if (shown(found).accounts.length > 0)
        return response('default').json(problem(409), { status: 409 });
      state.apps = state.apps.filter((a) => a !== found);
      changed(found.id);
      return response(204).empty();
    }),
  ];
}
