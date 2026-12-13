// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { connectorKeys, refusedOr } from '../connectorQueries';

export type OwnApp = components['schemas']['ConnectorOwnApp'];
type NewOwnApp = components['schemas']['ConnectorOwnAppRequest'];

/** The caller's own OAuth apps, with the accounts connected with each
 * (connector_app.updated); never a secret. */
export function useOwnApps(enabled = true) {
  return useQuery({
    queryKey: connectorKeys.apps,
    enabled,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/connector-apps');
      if (error) fail(error, response);
      return data.items;
    },
  });
}

function useRefreshApps() {
  const queryClient = useQueryClient();
  return () => queryClient.invalidateQueries({ queryKey: connectorKeys.apps });
}

/** Keeps an app the caller registered at Google, its secret sealed. */
export function useAddOwnApp() {
  const refresh = useRefreshApps();
  return useMutation({
    mutationFn: async (body: NewOwnApp) => {
      const { data, error, response } = await api.POST('/connector-apps', { body });
      if (error) refusedOr(error, response);
      return data;
    },
    onSuccess: refresh,
  });
}

/** Replaces the secret of one of the caller's apps. */
export function useReplaceOwnAppSecret(appId: string) {
  const refresh = useRefreshApps();
  return useMutation({
    mutationFn: async (clientSecret: string) => {
      const { data, error, response } = await api.PATCH('/connector-apps/{appId}', {
        params: { path: { appId } },
        body: { clientSecret },
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: refresh,
  });
}

/** Removes one of the caller's apps; refused while an account uses it. */
export function useRemoveOwnApp(appId: string) {
  const refresh = useRefreshApps();
  return useMutation({
    mutationFn: async () => {
      const { error, response } = await api.DELETE('/connector-apps/{appId}', {
        params: { path: { appId } },
      });
      if (error) fail(error, response);
    },
    onSuccess: refresh,
  });
}
