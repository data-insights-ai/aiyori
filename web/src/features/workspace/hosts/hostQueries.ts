// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { workspaceKeys } from '../queries';

export type InternalHost = components['schemas']['InternalHost'];

/** The internal hosts, for admins; `hosts.changed` refetches them. */
export function useInternalHosts() {
  return useQuery({
    queryKey: workspaceKeys.hosts,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/workspace/internal-hosts');
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** Allows an entry (`host`, written `host:port`) or removes it; the list refetches. */
export function useSetHost() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ host, allow }: { host: string; allow: boolean }) => {
      const params = { params: { path: { host } } };
      const { error, response } = allow
        ? await api.PUT('/workspace/internal-hosts/{host}', params)
        : await api.DELETE('/workspace/internal-hosts/{host}', params);
      if (error) fail(error, response);
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: workspaceKeys.hosts }),
  });
}
