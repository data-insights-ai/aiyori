// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { assistantKeys } from '..';

export type EventRule = components['schemas']['AssistantEventRule'];
export type EventRuleRequest = components['schemas']['AssistantEventRuleRequest'];
export type EventRuleKind = components['schemas']['AssistantEventRuleKind'];

/** A channel's event rules, oldest first, for everyone who reads it. */
export function useEventRules(channelId: string) {
  return useQuery({
    queryKey: assistantKeys.eventRules(channelId),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/assistant-event-rules', {
        params: { query: { channelId } },
      });
      if (error) fail(error, response);
      return data.items;
    },
  });
}

function useRefresh(channelId: string) {
  const queryClient = useQueryClient();
  return () => queryClient.invalidateQueries({ queryKey: assistantKeys.eventRules(channelId) });
}

export function useCreateEventRule(channelId: string) {
  const refresh = useRefresh(channelId);
  return useMutation({
    mutationFn: async (body: EventRuleRequest) => {
      const { data, error, response } = await api.POST('/assistant-event-rules', { body });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: refresh,
  });
}

/** Pauses or resumes a rule, on the version the list shows. */
export function usePauseEventRule(channelId: string) {
  const refresh = useRefresh(channelId);
  return useMutation({
    mutationFn: async ({ rule, paused }: { rule: EventRule; paused: boolean }) => {
      const { data, error, response } = await api.PATCH('/assistant-event-rules/{eventRuleId}', {
        params: { path: { eventRuleId: rule.id } },
        body: { version: rule.updatedAt, paused },
      });
      if (error) fail(error, response);
      return data;
    },
    onSettled: refresh,
  });
}

export function useDeleteEventRule(channelId: string) {
  const refresh = useRefresh(channelId);
  return useMutation({
    mutationFn: async (eventRuleId: string) => {
      const { error, response } = await api.DELETE('/assistant-event-rules/{eventRuleId}', {
        params: { path: { eventRuleId } },
      });
      if (error) fail(error, response);
    },
    onSuccess: refresh,
  });
}
