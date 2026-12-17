// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../api/client';
import { fail } from '../../api/problem';
import type { components, operations } from '../../api/schema.gen';
import { plainOnly } from '../chat';

export type ChannelEntry = components['schemas']['ChannelEntry'];
export type ChannelEntryChange = components['schemas']['ChannelEntryChange'];
export type AssistantNote = components['schemas']['AssistantNote'];

// channel-entries.changed on the channel's topic and assistant-notes.changed
// on the person's own invalidate these keys (the feature's realtime.ts).
// The listings of one channel share its entries' key, so its event makes
// each stale.
export const memoryKeys = {
  entries: (channelId: string) => ['memory', 'entries', channelId] as const,
  automation: (channelId: string) => ['memory', 'entries', channelId, 'automation'] as const,
  ofMessage: (channelId: string, messageId: string) =>
    ['memory', 'entries', channelId, 'message', messageId] as const,
  notes: (assistantId: string) => ['memory', 'notes', assistantId] as const,
  allNotes: ['memory', 'notes'] as const,
};

type EntryQuery = NonNullable<NonNullable<operations['listChannelEntries']['parameters']['query']>>;

/** One page of a channel's entries. */
async function entriesPage(channelId: string, query: EntryQuery) {
  const { data, error, response } = await api.GET('/channels/{channelId}/entries', {
    params: { path: { channelId }, query: { limit: 200, ...query } },
  });
  if (error) fail(error, response);
  return data;
}

/** A channel's entries, proposed and confirmed, every page of them: the
 * record shows them grouped, so it needs them all (a channel keeps at
 * most 200 proposals, but more confirmed entries). */
export function useChannelEntries(channelId: string) {
  return useQuery({
    queryKey: memoryKeys.entries(channelId),
    queryFn: async () => {
      const items: ChannelEntry[] = [];
      let cursor: string | undefined;
      do {
        const page = await entriesPage(channelId, cursor ? { cursor } : {});
        items.push(...page.items);
        cursor = page.nextCursor;
      } while (cursor);
      return items;
    },
  });
}

/** The newest 200 entries automation wrote in a channel, and whether they
 * are all of them: what the messages show under them. */
export function useAutomationEntries(channelId: string, enabled: boolean) {
  return useQuery({
    queryKey: memoryKeys.automation(channelId),
    enabled,
    queryFn: async () => {
      const page = await entriesPage(channelId, { by: 'automation', order: 'newest' });
      return { items: page.items, complete: page.nextCursor === undefined };
    },
  });
}

/** The entries automation wrote from one message, for a message older
 * than the newest 200 of them. */
export function useMessageAutomationEntries(
  channelId: string,
  messageId: string,
  enabled: boolean,
) {
  return useQuery({
    queryKey: memoryKeys.ofMessage(channelId, messageId),
    enabled,
    queryFn: async () => (await entriesPage(channelId, { by: 'automation', messageId })).items,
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
