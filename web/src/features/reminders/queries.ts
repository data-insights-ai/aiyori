// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQueries, useQueryClient } from '@tanstack/react-query';

import { api } from '../../api/client';
import { fail } from '../../api/problem';
import type { components } from '../../api/schema.gen';
import { chatKeys } from '../chat';
import { useLaterPages, refreshLater, scheduleKeys } from '../scheduledmessages';

export type Reminder = components['schemas']['Reminder'];

/** The person's due reminders (due) or those still waiting, by their
 * time, a page at a time. */
export function useReminderPages(due: boolean) {
  return useLaterPages([...scheduleKeys.reminders, 'pages', due], async (page) => {
    const { data, error, response } = await api.GET('/reminders', {
      params: { query: { due, ...page } },
    });
    if (error) fail(error, response);
    return data;
  });
}

function useReminderMutation<T>(run: (input: T) => Promise<unknown>) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: run,
    onSuccess: () => refreshLater(queryClient, scheduleKeys.reminders),
  });
}

export function useCreateReminder() {
  return useReminderMutation(async (body: components['schemas']['ReminderRequest']) => {
    const { data, error, response } = await api.POST('/reminders', { body });
    if (error) fail(error, response);
    return data;
  });
}

export function useUpdateReminder() {
  return useReminderMutation(
    async ({ id, ...body }: components['schemas']['ReminderChange'] & { id: string }) => {
      const { error, response } = await api.PATCH('/reminders/{reminderId}', {
        params: { path: { reminderId: id } },
        body,
      });
      if (error) fail(error, response);
    },
  );
}

export function useCompleteReminder() {
  return useReminderMutation(async (id: string) => {
    const { error, response } = await api.DELETE('/reminders/{reminderId}', {
      params: { path: { reminderId: id } },
    });
    if (error) fail(error, response);
  });
}

/** The messages the reminders are about, keyed by id, and the ids of
 * those the person can no longer read. */
export interface ReminderMessages {
  messages: ReadonlyMap<string, components['schemas']['Message']>;
  unavailable: ReadonlySet<string>;
  error: Error | null;
}

/** The messages of the reminders, one request per page of them (a page
 * is within what one request names), read through the API, which checks
 * that the person may still read each; an edit or delete refreshes them
 * (chatKeys.messagesByID). */
export function useReminderMessages(pages: readonly (readonly Reminder[])[]): ReminderMessages {
  const results = useQueries({
    queries: pages.map((page) => {
      const ids = [...new Set(page.flatMap((r) => (r.messageId ? [r.messageId] : [])))].sort();
      return {
        queryKey: [...chatKeys.messagesByID, ids],
        enabled: ids.length > 0,
        queryFn: async () => {
          const { data, error, response } = await api.GET('/messages', {
            params: { query: { messageIds: ids } },
          });
          if (error) fail(error, response);
          return data;
        },
      };
    }),
  });
  return {
    messages: new Map(results.flatMap((r) => r.data?.items.map((m) => [m.id, m] as const) ?? [])),
    unavailable: new Set(results.flatMap((r) => r.data?.unavailable ?? [])),
    error: results.find((r) => r.error)?.error ?? null,
  };
}
