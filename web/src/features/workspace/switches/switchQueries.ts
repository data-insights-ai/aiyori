// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { workspaceKeys } from '../queries';

export type KillSwitch = components['schemas']['Switch'];

/** The kill switches, for admins; `switches.changed` refetches them. */
export function useSwitches() {
  return useQuery({
    queryKey: workspaceKeys.switches,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/workspace/switches');
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** Switches a module or a part on or off; the list refetches. */
export function useSetSwitch() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ name, on }: { name: string; on: boolean }) => {
      const { error, response } = await api.PUT('/workspace/switches/{name}', {
        params: { path: { name } },
        body: { on },
      });
      if (error) fail(error, response);
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: workspaceKeys.switches }),
  });
}
