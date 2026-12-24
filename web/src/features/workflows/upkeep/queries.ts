// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { workflowKeys } from '../queries';

export type ChannelUpkeep = components['schemas']['ChannelUpkeep'];

/** What a channel's upkeep wrote last; workflow_run.changed and a changed
 * or deleted message make it stale (realtime.ts). */
export function useChannelDigest(channelId: string) {
  return useQuery({
    queryKey: workflowKeys.digest(channelId),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/channels/{channelId}/digest', {
        params: { path: { channelId } },
      });
      if (error) fail(error, response);
      return data;
    },
  });
}

/** Switches a channel's upkeep on as chosen, or changes it. */
export function useSetChannelUpkeep(channelId: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async (body: ChannelUpkeep) => {
      const { data, error, response } = await api.PUT('/channels/{channelId}/upkeep', {
        params: { path: { channelId } },
        body,
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: () => client.invalidateQueries({ queryKey: workflowKeys.channel(channelId) }),
  });
}
