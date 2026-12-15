// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useQuery } from '@tanstack/react-query';

import { api } from '../../api/client';
import { fail } from '../../api/problem';
import type { components } from '../../api/schema.gen';

// workflow.changed (realtime.ts) makes a channel's list stale and, with
// its id, that workflow and its versions.
export const workflowKeys = {
  all: ['workflows'] as const,
  kinds: ['workflows', 'kinds'] as const,
  channel: (channelId: string) => ['workflows', 'channel', channelId] as const,
  workflow: (workflowId: string) => ['workflows', 'workflow', workflowId] as const,
};

export type Workflow = components['schemas']['Workflow'];
export type WorkflowKind = components['schemas']['WorkflowKind'];

/** A channel's workflows, oldest first. */
export function useChannelWorkflows(channelId: string) {
  return useQuery({
    queryKey: workflowKeys.channel(channelId),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/workflows', {
        params: { query: { channelId } },
      });
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** The catalog of trigger and step kinds the editor builds its forms from. */
export function useWorkflowKinds() {
  return useQuery({
    queryKey: workflowKeys.kinds,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/workflow-kinds');
      if (error) fail(error, response);
      return data.items;
    },
    staleTime: Infinity,
  });
}
