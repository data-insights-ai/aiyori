// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useSyncExternalStore } from 'react';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { chatKeys, type Message } from '..';
import { onForgetAccount } from '../../identity';

export type NotAsked = components['schemas']['NotAskedAssistant'];

// The assistants a message of this tab named but did not ask, by message.
// Only postMessage's response tells them, to its author, so they live in
// this store, never in the query cache: a refetch would not bring them
// back, and they end with the page, as Slack's notices only you see do.
const byMessage = new Map<string, NotAsked[]>();
const listeners = new Set<() => void>();
const none: NotAsked[] = [];

// They are the author's: the next account in this tab sees none of them.
onForgetAccount(() => {
  byMessage.clear();
  changed();
});

function changed() {
  for (const listener of listeners) listener();
}

/** Keeps what a posted message did not ask, for the notice at it. */
export function rememberNotAsked(m: Message) {
  if (!m.notAsked || m.notAsked.length === 0) return;
  byMessage.set(m.id, m.notAsked);
  changed();
}

/** Drops the notice of one assistant at a message, or all of them. */
export function forgetNotAsked(messageId: string, assistantId?: string) {
  const left = (byMessage.get(messageId) ?? []).filter(
    (n) => assistantId !== undefined && n.assistantId !== assistantId,
  );
  if (left.length === 0) byMessage.delete(messageId);
  else byMessage.set(messageId, left);
  changed();
}

/** Forgets every notice; tests start clean with it. */
export function resetNotAsked() {
  byMessage.clear();
}

/** The assistants the caller's message did not ask. */
export function useNotAsked(messageId: string): NotAsked[] {
  return useSyncExternalStore(
    (listener) => {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
    () => byMessage.get(messageId) ?? none,
  );
}

/** Asks an assistant the message did not ask, once it is a member
 * (askAssistant); its reply arrives in the message's thread. */
export function useAskAssistant(message: Message) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (assistantId: string) => {
      const { data, error, response } = await api.POST('/messages/{messageId}/answers', {
        params: { path: { messageId: message.id } },
        body: { assistantId },
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: (reply) => {
      forgetNotAsked(message.id, reply.authorId);
      const root = reply.threadRootId ?? message.id;
      return Promise.all([
        queryClient.invalidateQueries({ queryKey: chatKeys.replies(root) }),
        queryClient.invalidateQueries({ queryKey: chatKeys.message(root) }),
        queryClient.invalidateQueries({ queryKey: chatKeys.messages(message.channelId) }),
      ]);
    },
  });
}
