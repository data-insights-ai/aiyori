// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  type QueryClient,
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query';

import { api } from '../../api/client';
import { fail } from '../../api/problem';
import type { components, operations } from '../../api/schema.gen';
import { plainOnly } from '../chat';
import { useMe } from '../identity';
import { acceptProposal, waitingKeys } from '../notify';

export type ChannelEntry = components['schemas']['ChannelEntry'];
export type ChannelEntryChange = components['schemas']['ChannelEntryChange'];
export type AssistantNote = components['schemas']['AgentNote'];

// channel-entries.changed on the channel's topic and agent-notes.changed
// on the person's own invalidate these keys (the feature's realtime.ts).
// The listings of one channel share its entries' key, so its event makes
// each stale.
export const memoryKeys = {
  all: ['memory'] as const,
  entries: (channelId: string) => ['memory', 'entries', channelId] as const,
  automation: (channelId: string) => ['memory', 'entries', channelId, 'automation'] as const,
  notes: (agentId: string) => ['memory', 'notes', agentId] as const,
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

/** A channel's entries as the reader is shown them: a guest only those in
 * effect. Ready once both are known. */
export function useShownEntries(channelId: string) {
  const { data, error } = useChannelEntries(channelId);
  const me = useMe().data;
  const guest = me?.role === 'guest';
  return {
    ready: data !== undefined && me !== undefined,
    items: me ? (data ?? []).filter((e) => e.inEffect || !guest) : [],
    guest,
    error,
  };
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

/** The entries automation wrote in a channel, newest first, 200 a page:
 * what the messages show under them. A message older than the oldest
 * loaded asks for the next page (MessageEntries), so the listing reaches
 * back only as far as the messages shown. */
export function useAutomationEntries(channelId: string, enabled: boolean) {
  return useInfiniteQuery({
    queryKey: memoryKeys.automation(channelId),
    enabled,
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) =>
      entriesPage(channelId, {
        by: 'automation',
        order: 'newest',
        ...(pageParam ? { cursor: pageParam } : {}),
      }),
    getNextPageParam: (page) => page.nextCursor,
  });
}

/** After a change the channel's record and what waits for the person
 * refetch. */
function refreshed(queryClient: QueryClient, channelId: string) {
  return Promise.all([
    queryClient.invalidateQueries({ queryKey: memoryKeys.entries(channelId) }),
    queryClient.invalidateQueries({ queryKey: waitingKeys.all }),
  ]);
}

/** Confirms a proposal with the person's edits (acceptProposal of a
 * recordEntry), or changes an entry. */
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
      if (confirm) {
        await acceptProposal(id, change);
        return;
      }
      const { error, response } = await api.PATCH('/channel-entries/{entryId}', {
        params: { path: { entryId: id } },
        body: change,
      });
      if (error) fail(error, response);
    },
    onSuccess: () => refreshed(queryClient, channelId),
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
    onSuccess: () => refreshed(queryClient, channelId),
  });
}

/** The caller's notes for one of their own assistants. */
export function useNotes(agentId: string) {
  return useQuery({
    queryKey: memoryKeys.notes(agentId),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/agents/{agentId}/notes', {
        params: { path: { agentId: agentId } },
      });
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** Adds a note (no id), changes one, or removes one (text null). */
export function useSaveNote(agentId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, text }: { id?: string; text: string | null }) => {
      const { error, response } =
        id === undefined
          ? await api.POST('/agents/{agentId}/notes', {
              params: { path: { agentId: agentId } },
              body: { text: text ?? '' },
            })
          : text === null
            ? await api.DELETE('/agent-notes/{noteId}', { params: { path: { noteId: id } } })
            : await api.PATCH('/agent-notes/{noteId}', {
                params: { path: { noteId: id } },
                body: { text },
              });
      if (error) fail(error, response);
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: memoryKeys.notes(agentId) }),
  });
}
