// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  type QueryClient,
  type QueryKey,
  queryOptions,
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query';

import { api, everyPage } from '../../api/client';
import { fail } from '../../api/problem';
import type { components } from '../../api/schema.gen';
import { channelKey, channelQuery, markedHere, mineKey, plainOrRefuse } from './encryptedHere';
import { slot } from '../slots';
import {
  bothWays,
  messagePage,
  type MessagePages,
  openPagesAt,
  refetchNewest,
  replyPage,
  windowed,
} from './pages';

export type Channel = components['schemas']['Channel'];
export type Message = components['schemas']['Message'];
export type NewMessage = components['schemas']['NewMessage'];

// Realtime events (the feature's realtime.ts) invalidate these keys; nothing polls.
export const chatKeys = {
  all: ['chat'] as const,
  mine: mineKey,
  directory: ['chat', 'directory'] as const,
  channel: channelKey,
  members: (id: string) => ['chat', 'members', id] as const,
  /** Who posts in a channel as an announcement channel (listChannelPosters). */
  posters: (id: string) => ['chat', 'posters', id] as const,
  messages: (id: string) => ['chat', 'messages', id] as const,
  /** Not a query: posting to a channel, whose last outcome the feed reads. */
  post: (id: string) => ['chat', 'post', id] as const,
  /** A channel's files: a message posted, edited or deleted there makes them stale. */
  files: (id: string) => ['chat', 'files', id] as const,
  /** Not a query: an event's "the channel has a new message", which
   * refetches only the newest page of `messages` (refetchNewestMessages). */
  newest: (id: string) => ['chat', 'messages', id, 'newest'] as const,
  /** Not a query: an event's "this message of the channel's own list
   * changed", which refetches only that message (refetchStreamed). */
  streamed: (channelId: string, messageId: string) =>
    ['chat', 'messages', channelId, 'streamed', messageId] as const,
  message: (id: string) => ['chat', 'message', id] as const,
  /** Messages read together by id (the reminders page): an edit or
   * delete of any message makes them stale. */
  messagesByID: ['chat', 'messages-by-id'] as const,
  replies: (rootId: string) => ['chat', 'replies', rootId] as const,
  /** Not a query: an event's "the thread has a new reply", which refetches
   * only the newest page of `replies` (refetchNewestReplies). */
  newestReplies: (rootId: string) => ['chat', 'replies', rootId, 'newest'] as const,
  /** The followed threads: a reply, a reaction on a first message or
   * reading a thread changes them. */
  threads: ['chat', 'threads'] as const,
  pins: (channelId: string) => ['chat', 'pins', channelId] as const,
  saved: ['chat', 'saved'] as const,
  presence: ['chat', 'presence'] as const,
  /** How the person arranged the sidebar, the same on each device. */
  sidebar: ['chat', 'sidebar'] as const,
  /** Message search results (search feature): an edit, a delete, retention
   * or an import changes what they show. */
  search: ['chat', 'search'] as const,
};

/** What a save changes: the saved list and how the message shows in its
 * channel, a thread and the pins; without its channel, in every one. */
export function savedKeys(channelId?: string, messageId?: string): QueryKey[] {
  const keys: QueryKey[] = [chatKeys.saved, ['chat', 'replies']];
  if (!channelId) return [...keys, ['chat', 'messages'], ['chat', 'pins'], ['chat', 'message']];
  keys.push(chatKeys.messages(channelId), chatKeys.pins(channelId));
  if (messageId) keys.push(chatKeys.message(messageId));
  return keys;
}

/** Every conversation of the caller; with readableBy only those that account reads too. */
export function useMyChannels(readableBy?: string) {
  return useQuery({
    queryKey: readableBy ? [...chatKeys.mine, readableBy] : chatKeys.mine,
    queryFn: async ({ client }: { client: QueryClient }) => {
      const marked = markedHere(client);
      const all = await everyPage(async (cursor) => {
        const { data, error, response } = await api.GET('/channels', {
          params: { query: { limit: 200, ...(readableBy ? { readableBy } : {}), ...cursor } },
        });
        if (error) fail(error, response);
        return data;
      });
      return markedAsHere(all, await marked);
    },
  });
}

export function useChannel(channelId: string) {
  return useQuery(channelQuery(channelId));
}

export function useMembers(channelId: string, enabled = true) {
  return useQuery({
    enabled,
    queryKey: chatKeys.members(channelId),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/channels/{channelId}/members', {
        params: { path: { channelId } },
      });
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** One message as the server has it. */
export function messageQuery(messageId: string) {
  return queryOptions({
    queryKey: chatKeys.message(messageId),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/messages/{messageId}', {
        params: { path: { messageId } },
      });
      if (error) fail(error, response);
      return data;
    },
  });
}

/** One message: the first of a thread, a poll in a document. */
export function useMessage(messageId: string) {
  return useQuery(messageQuery(messageId));
}

/** A channel's messages, newest page first; older pages load on demand,
 * and newer ones too when the pages start around a message
 * (openMessagesAt) instead of at the newest. */
export function useMessages(channelId: string) {
  return useInfiniteQuery({
    queryKey: chatKeys.messages(channelId),
    ...bothWays,
    queryFn: ({ pageParam }) => messagePage(channelId, pageParam),
  });
}

/** Starts a channel's pages around a message (a link, a read position)
 * or at the oldest (`after` the nil id): one request, however far back.
 * False when the request fails, as for a message not in the list. */
export function openMessagesAt(
  queryClient: QueryClient,
  channelId: string,
  at: { around: string } | { after: string },
): Promise<boolean> {
  return openPagesAt(queryClient, chatKeys.messages(channelId), at, (q) =>
    messagePage(channelId, q),
  );
}

/** Starts a channel's pages at the newest again, after a jump back. */
export function openNewestMessages(queryClient: QueryClient, channelId: string) {
  return queryClient.resetQueries({ queryKey: chatKeys.messages(channelId), exact: true });
}

/** Refetches the newest page of a channel (refetchNewest), of a new
 * message. */
export const refetchNewestMessages = (queryClient: QueryClient, channelId: string) =>
  refetchNewest(queryClient, chatKeys.messages(channelId), (q) => messagePage(channelId, q));

/** Refetches the newest page of a thread (refetchNewest), of a new reply. */
export const refetchNewestReplies = (queryClient: QueryClient, rootId: string) =>
  refetchNewest(queryClient, chatKeys.replies(rootId), (q) => replyPage(rootId, q));

/** The channel or thread of a `chatKeys.newest` or `chatKeys.newestReplies`
 * key, else undefined. */
export function newestOf(key: QueryKey): { channelId: string } | { rootId: string } | undefined {
  const [chat, list, id, newest] = key;
  if (chat !== 'chat' || newest !== 'newest' || typeof id !== 'string') return undefined;
  if (list === 'messages') return { channelId: id };
  return list === 'replies' ? { rootId: id } : undefined;
}

/** The channel and message of a `chatKeys.streamed` key, else undefined. */
export function streamedOf(key: QueryKey): { channelId: string; messageId: string } | undefined {
  const [chat, messages, channelId, streamed, messageId] = key;
  return chat === 'chat' &&
    messages === 'messages' &&
    streamed === 'streamed' &&
    typeof channelId === 'string' &&
    typeof messageId === 'string'
    ? { channelId, messageId }
    : undefined;
}

/** The request for a streamed message in flight, per query client and
 * message: a newer one aborts it, so flushes answered out of order never
 * write older text over newer. */
const streaming = new WeakMap<QueryClient, Map<string, AbortController>>();

/** An answer that streams in a channel's own list (a direct conversation
 * with an assistant, docs/explanation/assistants.md#who-pays): one request for that message (getMessage),
 * patched into the loaded pages, instead of the newest page at every
 * flush. The latest request wins: it aborts the one before, whose answer
 * is then dropped. A message the pages do not hold yet, or a failed
 * request, falls back to the newest page. */
export async function refetchStreamed(
  queryClient: QueryClient,
  channelId: string,
  messageId: string,
) {
  const key = chatKeys.messages(channelId);
  const has = (pages: MessagePages | undefined) =>
    pages?.pages.some((p) => p.items.some((m) => m.id === messageId)) ?? false;
  if (!has(queryClient.getQueryData<MessagePages>(key))) {
    await refetchNewestMessages(queryClient, channelId);
    return;
  }
  const inFlight = streaming.get(queryClient) ?? new Map<string, AbortController>();
  streaming.set(queryClient, inFlight);
  inFlight.get(messageId)?.abort();
  const controller = new AbortController();
  inFlight.set(messageId, controller);
  const { data } = await api
    .GET('/messages/{messageId}', { params: { path: { messageId } }, signal: controller.signal })
    .catch(() => ({ data: undefined }));
  if (controller.signal.aborted) return; // a newer request answers
  inFlight.delete(messageId);
  const old = queryClient.getQueryData<MessagePages>(key);
  if (!data || !old || !has(old)) {
    await refetchNewestMessages(queryClient, channelId);
    return;
  }
  queryClient.setQueryData<MessagePages>(key, {
    ...old,
    pages: old.pages.map((p) => ({
      ...p,
      items: p.items.map((m) => (m.id === messageId ? data : m)),
    })),
  });
}

/** Refetches what one's own change in a channel touches; `thread` names
 * the thread a reply or a thread's first message belongs to. One's own
 * messages never change one's unread counts, so the costly conversation
 * list is left alone. The next message of a place goes out once this
 * settles, so it waits for the messages, not for the channel. */
export function useChannelChanged() {
  const queryClient = useQueryClient();
  return (channelId: string, thread?: string, isNew = false) => {
    const posted = isNew && thread === undefined;
    const replied = isNew && thread !== undefined;
    void queryClient.invalidateQueries({ queryKey: chatKeys.channel(channelId) });
    return Promise.all([
      // One's own new message shows at the newest, so the feed goes there.
      posted && windowed(queryClient, chatKeys.messages(channelId))
        ? openNewestMessages(queryClient, channelId)
        : posted
          ? refetchNewestMessages(queryClient, channelId)
          : queryClient.invalidateQueries({ queryKey: chatKeys.messages(channelId) }),
      ...(thread === undefined
        ? []
        : [
            replied
              ? refetchNewestReplies(queryClient, thread)
              : queryClient.invalidateQueries({ queryKey: chatKeys.replies(thread) }),
            queryClient.invalidateQueries({ queryKey: chatKeys.message(thread) }),
          ]),
    ]);
  };
}

/** Posts a message; `taken` hears that the server has it, before the
 * messages that show it were fetched. */
export function usePostMessage(channelId: string, taken?: (body: NewMessage) => void) {
  const changed = useChannelChanged();
  const channel = useChannel(channelId).data;
  return useMutation({
    mutationKey: chatKeys.post(channelId),
    mutationFn: async (body: NewMessage) => {
      if (channel?.encrypted) {
        // An encrypted channel takes ciphertext only (ADR 0006); without
        // sealing its composer is not shown (Composer), so this is not
        // reached.
        const sealing = slot('sealing')[0];
        if (sealing) return sealing.post(channelId, body);
        return Promise.reject(new Error('end-to-end encryption is not installed'));
      }
      await plainOrRefuse(channel);
      const { data, error, response } = await api.POST('/channels/{channelId}/messages', {
        params: { path: { channelId } },
        body,
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: (m, body) => {
      taken?.(body);
      return changed(channelId, m.threadRootId, true);
    },
  });
}

export function useEditMessage(channelId: string) {
  const changed = useChannelChanged();
  const channel = useChannel(channelId).data;
  return useMutation({
    mutationFn: async ({ messageId, markdown }: { messageId: string; markdown: string }) => {
      await plainOrRefuse(channel);
      const { data, error, response } = await api.PATCH('/messages/{messageId}', {
        params: { path: { messageId } },
        body: { markdown },
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: (m) => changed(channelId, m.threadRootId ?? m.id),
  });
}

export function useDeleteMessage(channelId: string) {
  const changed = useChannelChanged();
  return useMutation({
    mutationFn: async (message: Message) => {
      const { error, response } = await api.DELETE('/messages/{messageId}', {
        params: { path: { messageId: message.id } },
      });
      if (error) fail(error, response);
    },
    onSuccess: (_, m) => changed(channelId, m.threadRootId ?? m.id),
  });
}

/** The queries that show a message's reactions. */
export function reactionKeys(m: { channelId: string; id: string; threadRootId?: string }) {
  return [
    chatKeys.messages(m.channelId),
    chatKeys.message(m.id),
    ...(m.threadRootId === undefined ? [] : [chatKeys.replies(m.threadRootId)]),
    chatKeys.threads,
  ];
}

/** Refetches what shows a message after the caller changed how it shows
 * (a reaction, an answer, a vote, a closed poll). */
export const refetchShown = (queryClient: QueryClient, m: Parameters<typeof reactionKeys>[0]) =>
  Promise.all(reactionKeys(m).map((queryKey) => queryClient.invalidateQueries({ queryKey })));

/** Conversations encrypted as this browser holds them (markedHere): a
 * picker of where to write offers no channel marked here. */
export function markedAsHere(items: Channel[], here: ReadonlySet<string>): Channel[] {
  return items.map((c) => (here.has(c.id) ? { ...c, encrypted: true } : c));
}
