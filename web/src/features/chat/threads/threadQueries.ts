// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  type QueryClient,
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import { closeReadAlerts } from '../../../worker/register';
import { notifyKeys } from '../../notify';
import { bothWays, openPagesAt, type PageParam, chatKeys } from '..';
import { quietChange } from '../../../ui/failedChanges';

/** One message, the first of a thread. */
export function useMessage(messageId: string) {
  return useQuery({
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

async function replyPage(rootId: string, query: PageParam) {
  const { data, error, response } = await api.GET('/messages/{messageId}/replies', {
    params: { path: { messageId: rootId }, query: query ?? {} },
  });
  if (error) fail(error, response);
  return data;
}

/** A thread's replies, newest page first; older pages load on demand,
 * and newer ones too when the pages start around a reply (openRepliesAt,
 * a permalink). */
export function useReplies(rootId: string) {
  return useInfiniteQuery({
    queryKey: chatKeys.replies(rootId),
    ...bothWays,
    queryFn: ({ pageParam }) => replyPage(rootId, pageParam),
  });
}

/** Starts a thread's pages around one reply: one request, however far
 * back it is. */
export function openRepliesAt(queryClient: QueryClient, rootId: string, replyId: string) {
  return openPagesAt(queryClient, chatKeys.replies(rootId), { around: replyId }, (q) =>
    replyPage(rootId, q),
  );
}

/** Starts a thread's pages at the newest again. */
export function openNewestReplies(queryClient: QueryClient, rootId: string) {
  return queryClient.resetQueries({ queryKey: chatKeys.replies(rootId), exact: true });
}

/** Moves the caller's read position in a channel; the unread counts, the
 * inbox and the notifications it reads refetch. */
export function useMarkRead(channelId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    meta: quietChange,
    mutationFn: async (messageId: string) => {
      const { error, response } = await api.POST('/channels/{channelId}/read', {
        params: { path: { channelId } },
        body: { messageId },
      });
      if (error) fail(error, response);
    },
    onSuccess: () => {
      // Read here: this browser's alerts of the main view are old news,
      // not those of its threads, which have read positions of their own.
      closeReadAlerts(channelId);
      return Promise.all([
        queryClient.invalidateQueries({ queryKey: chatKeys.mine }),
        queryClient.invalidateQueries({ queryKey: notifyKeys.all }),
      ]);
    },
  });
}
