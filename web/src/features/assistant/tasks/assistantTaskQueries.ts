// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { useIsGuest } from '../../identity';
import { scheduleKeys } from '../../scheduledmessages';

// Under the lists for later, so a resync after a reconnect refetches it
// with them.
export const assistantTaskKeys = [...scheduleKeys.all, 'assistant-tasks'] as const;

export type AssistantTask = components['schemas']['AssistantTask'];

/** What assistants do later: the person's own (no assistantId), or every
 * one of an assistant they manage. One page holds them all: the server
 * bounds a person's to 100. assistant-tasks.changed refetches. */
export function useAssistantTasks(assistantId?: string) {
  const guest = useIsGuest();
  return useQuery({
    queryKey: [...assistantTaskKeys, assistantId ?? 'mine'],
    enabled: !guest,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/assistant-tasks', {
        params: { query: { limit: 200, ...(assistantId ? { assistantId } : {}) } },
      });
      if (error) fail(error, response);
      return data.items;
    },
  });
}

export function useCancelAssistantTask() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (id: string) => {
      const { error, response } = await api.DELETE('/assistant-tasks/{assistantTaskId}', {
        params: { path: { assistantTaskId: id } },
      });
      if (error) fail(error, response);
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: assistantTaskKeys }),
  });
}
