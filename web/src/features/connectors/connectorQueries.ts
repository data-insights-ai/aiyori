// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../api/client';
import { fail, ProblemError } from '../../api/problem';
import type { components } from '../../api/schema.gen';
import { skillKeys } from '../assistant';
import { leaveFor } from '../../ui/navigation/leave';

export type ConnectorServer = components['schemas']['ConnectorServer'];
export type ConnectorServerRequest = components['schemas']['ConnectorServerRequest'];
export type Connector = components['schemas']['Connector'];
export type ConnectorConnection = components['schemas']['ConnectorConnection'];
export type ConnectionSide = components['schemas']['ConnectionSide'];
export type ConnectorScope = components['schemas']['ConnectorScope'];
export type ConnectorSignInRequest = components['schemas']['ConnectorSignInRequest'];
type ServerChange = components['schemas']['ConnectorServerChange'];
type ConnectorProblemReason = components['schemas']['ConnectorProblemReason'];

/** The keys of connectors' queries: the catalog (connector_server.updated),
 * the connectors of a scope (connector.updated) and the
 * connections of a side (connector_connection.updated) and the caller's
 * own apps (connector_app.updated). */
export const connectorKeys = {
  all: ['connectors'] as const,
  servers: ['connectors', 'servers'] as const,
  lists: ['connectors', 'list'] as const,
  list: (scope: ConnectorScope, ownerId?: string) =>
    ['connectors', 'list', scope, ownerId ?? ''] as const,
  connections: ['connectors', 'connections'] as const,
  apps: ['connectors', 'apps'] as const,
  connectionsOf: (side: string, ownerId?: string) =>
    ['connectors', 'connections', side, ownerId ?? ''] as const,
};

/** A connector step the server refused, with the reason. */
export class ConnectorRefused extends ProblemError {
  constructor(readonly reason: ConnectorProblemReason) {
    super(422, reason);
  }
}

/** Throws a refused connector step as ConnectorRefused, any other
 * failure as fail does. */
export function refusedOr(error: { status: number; title: string }, response: Response): never {
  if (error.status === 422 && 'reason' in error && typeof error.reason === 'string')
    throw new ConnectorRefused(error.reason as ConnectorProblemReason);
  fail(error, response);
}

function useRefresh() {
  const queryClient = useQueryClient();
  return () => queryClient.invalidateQueries({ queryKey: connectorKeys.all });
}

/** The query of the catalog: the remote servers and agents admins
 * allowed, and the built-in connectors. */
export const serversQuery = {
  queryKey: connectorKeys.servers,
  queryFn: async () => {
    const { data, error, response } = await api.GET('/connector-servers');
    if (error) fail(error, response);
    return data.items;
  },
};

/** The catalog. */
export function useConnectorServers() {
  return useQuery(serversQuery);
}

export function useCreateConnectorServer() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (body: ConnectorServerRequest) => {
      const { data, error, response } = await api.POST('/connector-servers', { body });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: refresh,
  });
}

/** Lets channels without a sign-in of their own use the organization's,
 * or stops it, or turns a built-in connector on or off for everyone;
 * admins only. */
export function useUpdateConnectorServer(id: string) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (body: ServerChange) => {
      const { data, error, response } = await api.PATCH('/connector-servers/{serverId}', {
        params: { path: { serverId: id } },
        body,
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: refresh,
  });
}

/** A deletion that takes imported skills with it: a catalog entry's or a
 * connector's. */
function useDeleteWithSkills(remove: () => Promise<{ error?: unknown; response: Response }>) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async () => {
      const { error, response } = await remove();
      if (error) fail(error as { status: number; title: string }, response);
    },
    onSuccess: () =>
      Promise.all([
        queryClient.invalidateQueries({ queryKey: connectorKeys.all }),
        queryClient.invalidateQueries({ queryKey: skillKeys.all }),
      ]),
  });
}

export function useDeleteConnectorServer(id: string) {
  return useDeleteWithSkills(() =>
    api.DELETE('/connector-servers/{serverId}', { params: { path: { serverId: id } } }),
  );
}

/** The connectors of a scope the caller manages: of ownerId, or of every
 * owner for an admin without it. */
export function useConnectors(scope: ConnectorScope, ownerId?: string) {
  return useQuery({
    queryKey: connectorKeys.list(scope, ownerId),
    queryFn: () => connectorsOf(scope, ownerId),
  });
}

async function connectorsOf(scope: ConnectorScope, ownerId: string | undefined) {
  const query = ownerId ? { scope, ownerId } : { scope };
  const { data, error, response } = await api.GET('/connectors', { params: { query } });
  if (error) fail(error, response);
  return data.items;
}

export function useCreateConnector() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (body: { serverId: string; scope: ConnectorScope; ownerId?: string }) => {
      const { data, error, response } = await api.POST('/connectors', { body });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: refresh,
  });
}

export function useDeleteConnector(id: string) {
  return useDeleteWithSkills(() =>
    api.DELETE('/connectors/{connectorId}', { params: { path: { connectorId: id } } }),
  );
}

/** Queues the import of the server's skills; connector.updated tells how it went. */
export function useImportConnectorSkills(id: string) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async () => {
      const { data, error, response } = await api.POST('/connectors/{connectorId}/skill-import', {
        params: { path: { connectorId: id } },
      });
      if (error) refusedOr(error, response);
      return data;
    },
    onSuccess: refresh,
  });
}

/** The query of the connections of a side the caller manages; never a
 * token. */
export function connectionsQuery(side: ConnectionSide, ownerId?: string) {
  return {
    queryKey: connectorKeys.connectionsOf(side, ownerId),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/connector-connections', {
        params: { query: { side, ...(ownerId ? { ownerId } : {}) } },
      });
      if (error) fail(error, response);
      return data.items;
    },
  };
}

/** The connections of a side the caller manages. */
export function useConnections(side: ConnectionSide, ownerId?: string) {
  return useQuery(connectionsQuery(side, ownerId));
}

/** Starts signing a side in at a server's authorization server; at a
 * built-in connector, a person's account with the accesses asked for, and
 * the page the browser comes back to. */
export function useStartConnectorSignIn() {
  return useMutation({
    mutationFn: async (body: ConnectorSignInRequest) => {
      const { data, error, response } = await api.POST('/connector-connections/sign-in', {
        body,
      });
      if (error) refusedOr(error, response);
      leaveFor(data.url);
    },
  });
}

/** Finishes a sign-in with what the authorization server sent back. */
export function useFinishConnectorSignIn() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (body: { state: string; code?: string; iss?: string; error?: string }) => {
      const { data, error, response } = await api.POST('/connector-connections/sign-in/finish', {
        body,
      });
      if (error) refusedOr(error, response);
      return data;
    },
    onSuccess: refresh,
  });
}

/** Sets what a person's connection to a built-in connector may be used
 * for, of what its grant holds. */
export function useUpdateConnection(id: string) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (accesses: string[]) => {
      const { data, error, response } = await api.PATCH('/connector-connections/{connectionId}', {
        params: { path: { connectionId: id } },
        body: { accesses },
      });
      if (error) refusedOr(error, response);
      return data;
    },
    onSuccess: refresh,
  });
}

export function useDisconnect(id: string) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async () => {
      const { error, response } = await api.DELETE('/connector-connections/{connectionId}', {
        params: { path: { connectionId: id } },
      });
      if (error) fail(error, response);
    },
    onSuccess: refresh,
  });
}

/** Connects a side to a server that takes a credential, such as an
 * outside agent's API key; the credential is never read back. */
export function useConnectWithToken() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (body: components['schemas']['ConnectorTokenRequest']) => {
      const { data, error, response } = await api.POST('/connector-connections/token', { body });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: refresh,
  });
}
