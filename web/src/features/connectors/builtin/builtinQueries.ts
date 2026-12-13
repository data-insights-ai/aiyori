// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { QueryClient } from '@tanstack/react-query';

import {
  type ConnectorConnection,
  type ConnectorServer,
  connectionsQuery,
  serversQuery,
  useConnections,
  useConnectorServers,
  useStartConnectorSignIn,
} from '../connectorQueries';

/** The catalog's built-in connector of that name (Google, migration 00003). */
const builtin = (name: string) => (s: ConnectorServer) => s.kind === 'builtin' && s.name === name;

/** A built-in connector as the catalog has it, and the caller's accounts
 * there, oldest first; undefined while loading. The server is undefined
 * where Aiyori has no such connector; accounts are none while an admin
 * turned it off. */
export function useBuiltinConnector(name: string): {
  server: ConnectorServer | undefined;
  accounts: ConnectorConnection[] | undefined;
  error: Error | null;
} {
  const servers = useConnectorServers();
  const connections = useConnections('person');
  const server = servers.data?.find(builtin(name));
  return {
    server,
    accounts: servers.data && connections.data && accountsOf(server, connections.data),
    error: servers.error ?? connections.error,
  };
}

function accountsOf(server: ConnectorServer | undefined, list: ConnectorConnection[]) {
  return server?.enabled ? list.filter((c) => c.serverId === server.id) : [];
}

/** The caller's accounts at a built-in connector as the server has them
 * now, for a step that only then needs to know (a call that was refused). */
export async function fetchBuiltinAccounts(
  queries: QueryClient,
  name: string,
): Promise<ConnectorConnection[]> {
  const [servers, list] = await Promise.all([
    queries.query({ ...serversQuery, staleTime: 0 }),
    queries.query({ ...connectionsQuery('person'), staleTime: 0 }),
  ]);
  return accountsOf(servers.find(builtin(name)), list);
}

/** Leaves for a built-in connector's provider to connect an account of the
 * caller's, or to add accesses to one (`account`), with the installation's
 * app or one of the caller's own (`appId`), and comes back to `returnTo`. */
export function useConnectBuiltin(name: string) {
  const servers = useConnectorServers();
  const start = useStartConnectorSignIn();
  const serverId = servers.data?.find(builtin(name))?.id;
  return {
    ...start,
    ready: serverId !== undefined,
    connect: (
      accesses: string[],
      options: { account?: string; appId?: string; returnTo?: string } = {},
    ) => {
      if (serverId) start.mutate({ serverId, side: 'person', accesses, ...options });
    },
  };
}
