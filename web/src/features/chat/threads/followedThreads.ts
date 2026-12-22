// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useInfiniteQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { useEffect, useRef } from 'react';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import { closeReadAlerts } from '../../../worker/register';
import type { components } from '../../../api/schema.gen';
import { useAttended } from '../presence';
import { chatKeys } from '..';
import { quietChange } from '../../../ui/failedChanges';

export type FollowedThread = components['schemas']['FollowedThread'];
type Message = components['schemas']['Message'];

/** The threads the caller follows, newest reply first, or only those with
 * unread replies; older pages on demand. */
export function useMyThreads(unread = false) {
  return useInfiniteQuery({
    queryKey: [...chatKeys.threads, unread ? 'unread' : 'all'],
    initialPageParam: undefined as string | undefined,
    queryFn: async ({ pageParam }) => {
      const query = {
        ...(unread ? { unread } : {}),
        ...(pageParam === undefined ? {} : { cursor: pageParam }),
      };
      const { data, error, response } = await api.GET('/threads', { params: { query } });
      if (error) fail(error, response);
      return data;
    },
    getNextPageParam: (page) => page.nextCursor,
  });
}

/** How many followed threads have new replies, from the loaded pages of
 * those (listMyThreads?unread=true). */
export function useUnreadThreads(): number {
  return useMyThreads(true).data?.pages.flatMap((p) => p.items).length ?? 0;
}

/** Marks every followed thread read up to its newest reply
 * (markAllThreadsRead); the threads refetch. */
export function useMarkAllThreadsRead() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async () => {
      const { error, response } = await api.POST('/threads/read');
      if (error) fail(error, response);
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: chatKeys.threads }),
  });
}

/** Moves the caller's read position in a thread; the threads refetch, and
 * this browser's alerts of the thread close. */
function useMarkThreadRead(channelId: string, rootId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    meta: quietChange,
    mutationFn: async (messageId: string) => {
      const { error, response } = await api.POST('/messages/{messageId}/read', {
        params: { path: { messageId: rootId } },
        body: { messageId },
      });
      if (error) fail(error, response);
    },
    onSuccess: () => {
      closeReadAlerts(channelId, rootId);
      return queryClient.invalidateQueries({ queryKey: chatKeys.threads });
    },
  });
}

/** What marking a list shown read covers: its newest message, and when
 * the latest answer in it closed (key). An assistant's answer is posted
 * empty and is news when it closes, also when it is no longer the newest
 * message: marking the same message again reads it, as the server records
 * when the mark came. */
export function readMark(items: Message[]): { id: string; key: string } | undefined {
  const newest = items.at(-1);
  if (!newest) return undefined;
  const closed = items.reduce((at, m) => {
    const c = m.answer?.closedAt ?? '';
    return c > at ? c : at;
  }, '');
  return { id: newest.id, key: `${newest.id} ${closed}` };
}

/** Marks a thread read up to its newest reply while the person looks at it
 * (useAttended), once per reply and per answer that closes there (readMark), also in a thread the
 * caller does not follow, so a push that waited for it does not go. */
export function useThreadReadUpTo(channelId: string, rootId: string, replies: Message[]) {
  const { mutate } = useMarkThreadRead(channelId, rootId);
  const marked = useRef('');
  const attended = useAttended();
  const { id, key } = readMark(replies) ?? { id: '', key: '' };
  useEffect(() => {
    if (!attended || !id || key === marked.current) return;
    marked.current = key;
    mutate(id);
  }, [attended, id, key, mutate]);
}
