// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { hashKey, type InfiniteData, type QueryClient, type QueryKey } from '@tanstack/react-query';

import { api } from '../../api/client';
import { fail } from '../../api/problem';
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

/** One page of a channel's messages. */
export async function messagePage(channelId: string, query: PageParam) {
  const { data, error, response } = await api.GET('/channels/{channelId}/messages', {
    params: { path: { channelId }, query: query ?? {} },
  });
  if (error) fail(error, response);
  return data;
}

/** One page of a thread's replies. */
export async function replyPage(rootId: string, query: PageParam) {
  const { data, error, response } = await api.GET('/messages/{messageId}/replies', {
    params: { path: { messageId: rootId }, query: query ?? {} },
  });
  if (error) fail(error, response);
  return data;
}

/** Starts the pages under key (a channel's, a thread's) at the one `at`
 * asks for; false when that request fails. A refetch of the list started
 * meanwhile (an event about it) asked for the newest page; it is cancelled
 * before the pages are set, or it would replace them when it lands, and
 * started again after them, so the update it was for is fetched from
 * `at`. So is one the list took in meanwhile (refetchNewest), which the
 * page may not have. */
export async function openPagesAt(
  queryClient: QueryClient,
  key: QueryKey,
  at: { around: string } | { after: string },
  fetchPage: (at: PageParam) => Promise<MessagePage>,
): Promise<boolean> {
  await queryClient.cancelQueries({ queryKey: key, exact: true });
  const before = queryClient.getQueryData(key);
  const page = await fetchPage(at).catch(() => undefined);
  if (!page) return false;
  const changed =
    queryClient.isFetching({ queryKey: key, exact: true }) > 0 ||
    queryClient.getQueryData(key) !== before;
  await queryClient.cancelQueries({ queryKey: key, exact: true });
  queryClient.setQueryData<MessagePages>(key, { pages: [page], pageParams: [at] });
  if (changed) void queryClient.invalidateQueries({ queryKey: key, exact: true });
  return true;
}

/** The id `after` takes for the oldest messages. */
export const oldest = '00000000-0000-0000-0000-000000000000';

/** Whether the loaded pages under key stop short of the newest. */
export function windowed(queryClient: QueryClient, key: QueryKey): boolean {
  return Boolean(queryClient.getQueryData<MessagePages>(key)?.pages[0]?.prevCursor);
}

/** The loaded pages with a fresh newest page in front, and what it pushed
 * out of the first page behind it, in a page of its own once the next one
 * is full. No page grows past the server's: a refetch of the list asks for
 * as many pages as are loaded, and would drop what one held beyond that.
 * Undefined when the fresh page does not reach the loaded ones (more new
 * messages than a page holds): then every page must load again. */
export function withNewest(old: MessagePages, fresh: MessagePage): MessagePages | undefined {
  const [first, ...rest] = old.pages;
  const [, ...params] = old.pageParams;
  if (!first || first.items.length === 0)
    return { pages: [fresh, ...rest], pageParams: [undefined, ...params] };
  const ids = new Set(fresh.items.map((m) => m.id));
  if (!first.items.some((m) => ids.has(m.id))) return undefined;
  // The whole list in one page.
  if (!fresh.nextCursor) return { pages: [fresh], pageParams: [undefined] };
  const pushed = first.items.filter((m) => !ids.has(m.id));
  if (pushed.length === 0) {
    // A first page partly full (the last one after a message jumped to):
    // the fresh one also holds messages of those behind it.
    const behind = rest
      .map((page, i) => ({
        page: { ...page, items: page.items.filter((m) => !ids.has(m.id)) },
        param: params[i],
      }))
      .filter(({ page }) => page.items.length > 0);
    return {
      pages: [fresh, ...behind.map(({ page }) => page)],
      pageParams: [undefined, ...behind.map(({ param }) => param)],
    };
  }
  const behind = { cursor: fresh.nextCursor };
  const [next, ...older] = rest;
  if (next && next.items.length + pushed.length <= fresh.items.length)
    return {
      pages: [fresh, { ...next, items: [...pushed, ...next.items] }, ...older],
      pageParams: [undefined, behind, ...params.slice(1)],
    };
  return {
    pages: [fresh, { ...first, items: pushed }, ...rest],
    pageParams: [undefined, behind, ...params],
  };
}

/** How long a new message waits for its page before it is asked for once
 * more (ms): a request whose network went away under it would otherwise
 * hold the message back until it times out. Tests shorten it. */
export const newestWait = { ms: 5000 };

/** The newest page, by the first of two requests to answer when one takes
 * longer than newestWait; undefined when it failed. */
async function newestPage(
  fetchPage: (at: PageParam) => Promise<MessagePage>,
): Promise<MessagePage | undefined> {
  const first = fetchPage(undefined);
  let timer: ReturnType<typeof setTimeout> | undefined;
  const again = new Promise<MessagePage>((resolve, reject) => {
    timer = setTimeout(() => {
      fetchPage(undefined).then(resolve, reject);
    }, newestWait.ms);
    // One that failed is asked for with every page instead (refetchNewest).
    first.catch(() => {
      clearTimeout(timer);
      reject(new Error('the first request failed'));
    });
  });
  const page = await Promise.any([first, again]).catch(() => undefined);
  clearTimeout(timer);
  return page;
}

/** The latest started of the newest pages that landed, by list: requests
 * overlap (one's own message, a slow answer), and an older answer would
 * take back the message a newer one brought. */
const landed = new WeakMap<QueryClient, Map<string, number>>();
let started = 0;

/** Counts a request for the newest page of key as started; the returned
 * function says, once it lands, whether a later one did before it. */
function startNewest(queryClient: QueryClient, key: QueryKey): () => boolean {
  const order = ++started;
  const hash = hashKey(key);
  const lists = landed.get(queryClient) ?? new Map<string, number>();
  landed.set(queryClient, lists);
  return () => {
    if ((lists.get(hash) ?? 0) > order) return true;
    lists.set(hash, order);
    return false;
  };
}

/** A new message in the list under key: one request for its newest page,
 * instead of refetching every page loaded (an infinite query refetches
 * them all). While the pages are fetching (an older page, a jump), that
 * fetch would write back the pages it started from and drop the merge;
 * when the pages were fetched while the request ran (a reply refetched
 * them all), the fresh page may be the older one and would take back what
 * they gained, such as a reply count; then, and when the request fails,
 * every page loads again instead. A patch of one message (a streamed
 * answer) is no such fetch. */
export async function refetchNewest(
  queryClient: QueryClient,
  key: QueryKey,
  fetchPage: (at: PageParam) => Promise<MessagePage>,
) {
  const idle = () => queryClient.isFetching({ queryKey: key, exact: true }) === 0;
  const reload = () => queryClient.invalidateQueries({ queryKey: key, exact: true });
  if (!queryClient.getQueryData<MessagePages>(key)) {
    // The first load may answer from before the message, and a refetch
    // joins it: the list is read once more after it.
    if (!idle()) await reload().then(reload);
    return;
  }
  // Pages short of the newest reach it by paging on; nothing to merge. The
  // page that ends them may have been read before the message, though.
  if (windowed(queryClient, key)) {
    if (idle()) return;
    await fetchEnd(queryClient, key);
    if (!windowed(queryClient, key)) await reload();
    return;
  }
  if (idle()) {
    const fetched = watchFetches(queryClient, key);
    const overtaken = startNewest(queryClient, key);
    const fresh = await newestPage(fetchPage);
    const refetched = fetched();
    // One that failed holds nothing: every page loads again below.
    if (fresh && overtaken()) return;
    const old = queryClient.getQueryData<MessagePages>(key);
    // A jump meanwhile (openPagesAt) left the newest: the pages go there again.
    const still = !windowed(queryClient, key);
    const merged =
      fresh && old && idle() && !refetched && still ? withNewest(old, fresh) : undefined;
    if (merged) {
      queryClient.setQueryData(key, merged);
      return;
    }
  }
  await reload();
}

/** Resolves once the query of key fetches no more. */
function fetchEnd(queryClient: QueryClient, key: QueryKey): Promise<void> {
  const fetching = () => queryClient.isFetching({ queryKey: key, exact: true }) > 0;
  return new Promise((resolve) => {
    const stop = queryClient.getQueryCache().subscribe(() => {
      if (fetching()) return;
      stop();
      resolve();
    });
  });
}

/** Watches the query of key for a fetch that lands, not a write of its
 * data (setQueryData); the returned function stops watching and says
 * whether one did. */
function watchFetches(queryClient: QueryClient, key: QueryKey): () => boolean {
  const hash = hashKey(key);
  let fetched = false;
  const stop = queryClient.getQueryCache().subscribe((event) => {
    if (
      event.type === 'updated' &&
      event.action.type === 'success' &&
      event.action.manual !== true &&
      event.query.queryHash === hash
    )
      fetched = true;
  });
  return () => {
    stop();
    return fetched;
  };
}
