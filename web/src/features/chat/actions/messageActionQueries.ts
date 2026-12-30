// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useSyncExternalStore } from 'react';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { onForgetAccount } from '../../identity';
import { chatKeys, type Message, plainOnly, useChannelChanged } from '..';

type QuoteRequest = components['schemas']['QuoteRequest'];

/** Posts a message that quotes another (`quoteMessage`): a quote-reply in
 * its channel or thread, or a forward; the server reads quote and text, so
 * only into a channel known to be plain. `taken` hears that the server has
 * it, before the messages that show it were fetched. */
export function useQuoteMessage(taken?: (body: QuoteRequest) => void) {
  const changed = useChannelChanged();
  const client = useQueryClient();
  return useMutation({
    mutationFn: async ({ messageId, body }: { messageId: string; body: QuoteRequest }) => {
      await plainOnly(client, body.channelId);
      const { data, error, response } = await api.POST('/messages/{messageId}/quotes', {
        params: { path: { messageId } },
        body,
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: (m, { body }) => {
      taken?.(body);
      return changed(m.channelId, m.threadRootId, true);
    },
  });
}

/** Marks the conversation unread from a message on; the counts, the
 * channel's read position and the followed threads refetch. */
export function useMarkUnread() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (message: Message) => {
      const { error, response } = await api.POST('/messages/{messageId}/unread', {
        params: { path: { messageId: message.id } },
      });
      if (error) fail(error, response);
    },
    onSuccess: (_, m) =>
      Promise.all([
        queryClient.invalidateQueries({ queryKey: chatKeys.mine }),
        queryClient.invalidateQueries({ queryKey: chatKeys.channel(m.channelId) }),
        queryClient.invalidateQueries({ queryKey: chatKeys.threads }),
      ]),
  });
}

/** By which key (useKeptState) an edit keeps whether the help to write is
 * open: the message's menu may start it so. */
export const editHelpKey = (messageId: string) => `edit-help:${messageId}`;

/** Where a composer writes: a channel's own (`channel:<id>`) or a thread's
 * (`thread:<rootId>`). */
export function composerPlace(channelId: string, threadRootId?: string): string {
  return threadRootId === undefined ? `channel:${channelId}` : `thread:${threadRootId}`;
}

// The message each composer quotes next, by place: the action sits on the
// message and the composer elsewhere on the page, so they meet here, as
// notAsked.ts's notices do; a quote ends with the page.
const quoting = new Map<string, Message>();
const listeners = new Set<() => void>();

function changed() {
  for (const listener of listeners) listener();
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

/** Makes the composer of the message's own place quote it: its thread's
 * for a reply, the channel's otherwise. */
export function quoteInComposer(message: Message) {
  quoting.set(composerPlace(message.channelId, message.threadRootId), message);
  changed();
}

/** Gives the quote of a message that was not sent back to its composer,
 * unless the person chose another since. */
export function returnQuote(place: string, message: Message) {
  if (quoting.has(place)) return;
  quoting.set(place, message);
  changed();
}

/** Drops the quote of a composer, once sent or dismissed. */
export function dropQuote(place: string) {
  if (quoting.delete(place)) changed();
}

/** The message the composer at `place` quotes, if any. */
export function useQuoting(place: string): Message | undefined {
  return useSyncExternalStore(subscribe, () => quoting.get(place));
}

// The message a list is asked to edit (the up arrow in an empty composer),
// by the composer's place; the list keeps what is being edited.
const editing = new Map<string, string>();

/** Asks the list at `place` to edit the message. */
export function requestEdit(place: string, messageId: string) {
  editing.set(place, messageId);
  changed();
}

/** The message the list at `place` is asked to edit; take it with
 * `takeEditRequest` once acted on. */
export function useEditRequest(place: string | undefined): string | undefined {
  return useSyncExternalStore(subscribe, () =>
    place === undefined ? undefined : editing.get(place),
  );
}

export function takeEditRequest(place: string) {
  if (editing.delete(place)) changed();
}

// The thread whose reply field takes the focus as it opens: on a touch
// screen a reply chosen on a message (its swipe, "Reply in thread") is
// written at once; the thread focuses its heading otherwise.
let replying: string | undefined;

/** Asks the thread of `rootId` to focus its reply field as it opens. */
export function requestReply(rootId: string) {
  replying = rootId;
  changed();
}

/** Whether the thread of `rootId` is asked to focus its reply field; take
 * it with `takeReplyRequest` once focused. */
export function useReplyRequest(rootId: string | undefined): boolean {
  return useSyncExternalStore(subscribe, () => rootId !== undefined && replying === rootId);
}

/** Whether the thread of `rootId` is asked to focus its reply field, read
 * once as it opens. */
export function replyRequested(rootId: string): boolean {
  return replying === rootId;
}

export function takeReplyRequest(rootId: string) {
  if (replying !== rootId) return;
  replying = undefined;
  changed();
}

/** Forgets every quote, edit and reply request: on an account change, and so
 * tests start clean. */
export function resetComposerRequests() {
  quoting.clear();
  editing.clear();
  replying = undefined;
  changed();
}
onForgetAccount(resetComposerRequests);

/** Follows or unfollows the thread of a first message (followThread,
 * unfollowThread); the followed threads and the message refetch. */
export function useSetFollowing() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ message, follow }: { message: Message; follow: boolean }) => {
      const params = { params: { path: { messageId: message.id } } };
      const { error, response } = follow
        ? await api.PUT('/messages/{messageId}/follow', params)
        : await api.DELETE('/messages/{messageId}/follow', params);
      if (error) fail(error, response);
    },
    onSuccess: (_, { message }) =>
      Promise.all([
        queryClient.invalidateQueries({ queryKey: chatKeys.threads }),
        queryClient.invalidateQueries({ queryKey: chatKeys.message(message.id) }),
        queryClient.invalidateQueries({ queryKey: chatKeys.messages(message.channelId) }),
      ]),
  });
}
