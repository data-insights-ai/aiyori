// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { workflowKeys } from '../queries';

export type ChannelWorkflowLimits = components['schemas']['ChannelWorkflowLimits'];
export type ChannelWorkflowLimitsChange = components['schemas']['ChannelWorkflowLimitsChange'];
export type WorkflowLimitName = keyof components['schemas']['WorkflowLimits'];

/** A channel's own workflow limits with the workspace's; workflow.changed
 * of the channel makes them stale (realtime.ts). */
export function useChannelWorkflowLimits(channelId: string, enabled: boolean) {
  return useQuery({
    queryKey: workflowKeys.limits(channelId),
    enabled,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/channels/{channelId}/workflow-limits', {
        params: { path: { channelId } },
      });
      if (error) fail(error, response);
      return data;
    },
  });
}

/** Replaces the channel's own limits from the version read; a 409 means
 * someone changed them meanwhile. */
export function useSetChannelWorkflowLimits(channelId: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async (body: ChannelWorkflowLimitsChange) => {
      const { data, error, response } = await api.PUT('/channels/{channelId}/workflow-limits', {
        params: { path: { channelId } },
        body,
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: (data) => {
      client.setQueryData(workflowKeys.limits(channelId), data);
    },
  });
}
