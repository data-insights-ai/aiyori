// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { connectorKeys } from '../connectorQueries';
import { useBuiltinConnector } from './builtinQueries';

export type InstallationApp = components['schemas']['ConnectorInstallationApp'];
type InstallationAppRequest = components['schemas']['ConnectorInstallationAppRequest'];

/** Under the connectors' keys, so a change of the catalog entry
 * (connector_server.updated) makes it stale. */
const installationAppKey = (serverId: string) => [
  ...connectorKeys.all,
  'installation-app',
  serverId,
];

/** The installation's OAuth client of a built-in connector, for an
 * admin: null while nobody set it up, undefined while loading; never its
 * secret. */
export function useInstallationApp(name: string) {
  const { server, error } = useBuiltinConnector(name);
  const serverId = server?.id ?? '';
  const app = useQuery({
    queryKey: installationAppKey(serverId),
    enabled: serverId !== '',
    queryFn: async (): Promise<InstallationApp | null> => {
      const { data, error, response } = await api.GET(
        '/connector-servers/{serverId}/installation-app',
        {
          params: { path: { serverId } },
        },
      );
      if (response.status === 404) return null;
      if (error) fail(error, response);
      return data;
    },
  });
  return { server, app: app.data, error: error ?? app.error };
}

function useRefresh() {
  const queryClient = useQueryClient();
  return () => queryClient.invalidateQueries({ queryKey: connectorKeys.all });
}

/** Sets up or replaces the installation's client of a built-in connector. */
export function useSetInstallationApp(serverId: string) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (body: InstallationAppRequest) => {
      const { data, error, response } = await api.PUT(
        '/connector-servers/{serverId}/installation-app',
        {
          params: { path: { serverId } },
          body,
        },
      );
      if (error) fail(error, response);
      return data;
    },
    onSuccess: refresh,
  });
}

/** Removes the installation's client, with the accounts connected with it. */
export function useRemoveInstallationApp(serverId: string) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async () => {
      const { error, response } = await api.DELETE(
        '/connector-servers/{serverId}/installation-app',
        {
          params: { path: { serverId } },
        },
      );
      if (error) fail(error, response);
    },
    onSuccess: refresh,
  });
}
