// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../api/client';
import { fail } from '../../api/problem';
import type { components } from '../../api/schema.gen';
import { plainOnly } from '../chat';

export type ChannelEntry = components['schemas']['ChannelEntry'];
export type ChannelEntryChange = components['schemas']['ChannelEntryChange'];
export type AssistantNote = components['schemas']['AssistantNote'];

// channel-entries.changed on the channel's topic and assistant-notes.changed
// on the person's own invalidate these keys (the feature's realtime.ts).
export const memoryKeys = {
  entries: (channelId: string) => ['memory', 'entries', channelId] as const,
  notes: (assistantId: string) => ['memory', 'notes', assistantId] as const,
  allNotes: ['memory', 'notes'] as const,
};

/** A channel's entries, proposed and confirmed: one page of 200, as the
 * server bounds the proposals (200) and a page. */
export function useChannelEntries(channelId: string) {
  return useQuery({
    queryKey: memoryKeys.entries(channelId),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/channels/{channelId}/entries', {
        params: { path: { channelId }, query: { limit: 200 } },
      });
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** Confirms a proposal with the person's edits, or changes an entry. */
export function useSaveEntry(channelId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({
      id,
      confirm,
      change,
    }: {
      id: string;
      confirm: boolean;
      change: ChannelEntryChange;
    }) => {
      // The entry is the channel's text: never plain into an encrypted one
      // (docs/explanation/encryption.md, "In the browser").
      await plainOnly(queryClient, channelId);
      const params = { path: { entryId: id } };
      const { error, response } = confirm
        ? await api.POST('/channel-entries/{entryId}/confirmation', { params, body: change })
        : await api.PATCH('/channel-entries/{entryId}', { params, body: change });
      if (error) fail(error, response);
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: memoryKeys.entries(channelId) }),
  });
}

/** Rejects a proposal or removes a confirmed entry. */
export function useDeleteEntry(channelId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (id: string) => {
      const { error, response } = await api.DELETE('/channel-entries/{entryId}', {
        params: { path: { entryId: id } },
      });
      if (error) fail(error, response);
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: memoryKeys.entries(channelId) }),
  });
}

/** The caller's notes for one of their own assistants. */
export function useNotes(assistantId: string) {
  return useQuery({
    queryKey: memoryKeys.notes(assistantId),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/assistants/{assistantId}/notes', {
        params: { path: { assistantId } },
      });
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** Adds a note (no id), changes one, or removes one (text null). */
export function useSaveNote(assistantId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, text }: { id?: string; text: string | null }) => {
      const { error, response } =
        id === undefined
          ? await api.POST('/assistants/{assistantId}/notes', {
              params: { path: { assistantId } },
              body: { text: text ?? '' },
            })
          : text === null
            ? await api.DELETE('/assistant-notes/{noteId}', { params: { path: { noteId: id } } })
            : await api.PATCH('/assistant-notes/{noteId}', {
                params: { path: { noteId: id } },
                body: { text },
              });
      if (error) fail(error, response);
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: memoryKeys.notes(assistantId) }),
  });
}
