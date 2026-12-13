// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { InfiniteData, QueryClient, QueryKey } from '@tanstack/react-query';

import type { components } from '../../api/schema.gen';

/** A page of a list, a channel's or a thread's. */
export type MessagePage = components['schemas']['MessageList'];
/** What a page is asked by (listMessages, listReplies); undefined for the
 * newest. */
export type PageParam = { cursor: string } | { after: string } | { around: string } | undefined;
export type MessagePages = InfiniteData<MessagePage, PageParam>;

/** How a list (a channel's, a thread's) pages: from the newest, older
 * by nextCursor, newer by prevCursor where the pages start around one. */
export const bothWays = {
  initialPageParam: undefined as PageParam,
  getNextPageParam: (page: MessagePage): PageParam =>
    page.nextCursor ? { cursor: page.nextCursor } : undefined,
  getPreviousPageParam: (page: MessagePage): PageParam =>
    page.prevCursor ? { after: page.prevCursor } : undefined,
};

/** Starts the pages under key (a channel's, a thread's) at the one `at`
 * asks for; false when that request fails. A refetch of the list started
 * meanwhile (an event about it) asked for the newest page; it is cancelled
 * before the pages are set, or it would replace them when it lands, and
 * started again after them, so the update it was for is fetched from
 * `at`. */
export async function openPagesAt(
  queryClient: QueryClient,
  key: QueryKey,
  at: { around: string } | { after: string },
  fetchPage: (at: PageParam) => Promise<MessagePage>,
): Promise<boolean> {
  await queryClient.cancelQueries({ queryKey: key, exact: true });
  const page = await fetchPage(at).catch(() => undefined);
  if (!page) return false;
  const refetching = queryClient.isFetching({ queryKey: key, exact: true }) > 0;
  await queryClient.cancelQueries({ queryKey: key, exact: true });
  queryClient.setQueryData<MessagePages>(key, { pages: [page], pageParams: [at] });
  if (refetching) void queryClient.invalidateQueries({ queryKey: key, exact: true });
  return true;
}

/** The id `after` takes for the oldest messages. */
export const oldest = '00000000-0000-0000-0000-000000000000';
