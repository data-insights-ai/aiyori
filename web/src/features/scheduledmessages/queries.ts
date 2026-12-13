// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  type QueryClient,
  type QueryKey,
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query';

import { api } from '../../api/client';
import { fail } from '../../api/problem';
import type { components } from '../../api/schema.gen';
import { plainOnly } from '../chat';

export type ScheduledMessage = components['schemas']['ScheduledMessage'];

// Realtime events on the person's own topic (the feature's realtime.ts)
// invalidate these keys; nothing polls.
export const scheduleKeys = {
  all: ['schedule'] as const,
  drafts: ['schedule', 'drafts'] as const,
  scheduled: ['schedule', 'scheduled-messages'] as const,
  reminders: ['schedule', 'reminders'] as const,
  summary: ['schedule', 'summary'] as const,
  proposals: ['schedule', 'message-proposals'] as const,
};

/** Refetches a list for later after a change, and the summary that
 * counts it; drafts and reminders refresh through it too. */
export const refreshLater = (client: QueryClient, list: readonly string[]) =>
  Promise.all([
    client.invalidateQueries({ queryKey: list }),
    client.invalidateQueries({ queryKey: scheduleKeys.summary }),
  ]);

/** A list for later, the scheduled messages, drafts or reminders, a page
 * of 50 at a time; more come when the person asks (LoadMore.tsx). */
export function useLaterPages<T extends { nextCursor?: string }>(
  queryKey: QueryKey,
  page: (query: { limit: number; cursor?: string }) => Promise<T>,
) {
  return useInfiniteQuery({
    queryKey,
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) =>
      page({ limit: 50, ...(pageParam === undefined ? {} : { cursor: pageParam }) }),
    getNextPageParam: (last) => last.nextCursor,
  });
}

/** How many drafts, scheduled messages and due reminders there are, and
 * where drafts wait: what the sidebar shows without the lists. */
export function useScheduleSummary() {
  return useQuery({
    queryKey: scheduleKeys.summary,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/schedule-summary');
      if (error) fail(error, response);
      return data;
    },
  });
}

/** The person's scheduled and failed messages by send time, a page at a
 * time. */
export function useScheduledPages() {
  return useLaterPages([...scheduleKeys.scheduled, 'pages'], async (page) => {
    const { data, error, response } = await api.GET('/scheduled-messages', {
      params: { query: { ...page } },
    });
    if (error) fail(error, response);
    return data;
  });
}

function useScheduledMutation<T>(run: (input: T) => Promise<unknown>) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: run,
    onSuccess: () => refreshLater(queryClient, scheduleKeys.scheduled),
  });
}

/** Schedules a message; the server reads it, so only into a plain channel. */
export function useScheduleMessage() {
  const client = useQueryClient();
  return useScheduledMutation(async (body: components['schemas']['ScheduledMessageRequest']) => {
    await plainOnly(client, body.channelId);
    const { data, error, response } = await api.POST('/scheduled-messages', { body });
    if (error) fail(error, response);
    return data;
  });
}

/** Changes a scheduled message of channelId, as useScheduleMessage only of a
 * plain channel. */
export function useUpdateScheduled() {
  const client = useQueryClient();
  return useScheduledMutation(
    async ({
      id,
      channelId,
      ...body
    }: components['schemas']['ScheduledMessageChange'] & { id: string; channelId: string }) => {
      await plainOnly(client, channelId);
      const { error, response } = await api.PATCH('/scheduled-messages/{scheduledMessageId}', {
        params: { path: { scheduledMessageId: id } },
        body,
      });
      if (error) fail(error, response);
    },
  );
}

export function useCancelScheduled() {
  return useScheduledMutation(async (id: string) => {
    const { error, response } = await api.DELETE('/scheduled-messages/{scheduledMessageId}', {
      params: { path: { scheduledMessageId: id } },
    });
    if (error) fail(error, response);
  });
}
