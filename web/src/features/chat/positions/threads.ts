// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { InfiniteData, QueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { chatKeys } from '../queries';

type Sync = components['schemas']['Sync'];
type FollowedThread = components['schemas']['FollowedThread'];
type Pages = InfiniteData<components['schemas']['FollowedThreadList'], string | undefined>;

// The followed threads follow their positions as the conversations do
// (ADR 0032): a thread that got news or that a personal change names is
// refetched by its first message and put into the lists that show it.

/** Personal changes that change a followed thread, besides its position. */
const threadChanges = new Set(['thread.read', 'thread.followed', 'thread.unfollowed']);

/** Whether a list of followed threads is loaded: without one, nothing is
 * followed, as each loads whole when it is shown. */
export function threadsShown(queryClient: QueryClient): boolean {
  return queryClient
    .getQueriesData({ queryKey: chatKeys.threads })
    .some(([, d]) => d !== undefined);
}

/** Whether the sync says the followed threads load anew: a reset, the
 * first sync without a cursor too, which lists no thread positions, so a
 * thread that moved since the lists loaded is known only by loading them;
 * or every thread marked read at once. */
export function threadsAnew(sync: Sync): boolean {
  return sync.reset || sync.changes.some((c) => c.kind === 'thread.read' && !c.threadRootId);
}

/** The threads that moved: a position that differs from the one the lists
 * hold, or one they lack, and those a personal change names. */
export function movedThreads(held: Map<string, number>, sync: Sync): string[] {
  const ids = new Set<string>();
  for (const t of sync.threads) if (held.get(t.threadRootId) !== t.seq) ids.add(t.threadRootId);
  for (const c of sync.changes)
    if (c.threadRootId && threadChanges.has(c.kind)) ids.add(c.threadRootId);
  return [...ids];
}

/** The positions of the threads the loaded lists show. */
export function heldThreads(queryClient: QueryClient): Map<string, number> {
  const out = new Map<string, number>();
  for (const [, data] of queryClient.getQueriesData<Pages>({ queryKey: chatKeys.threads }))
    for (const page of data?.pages ?? []) for (const t of page.items) out.set(t.root.id, t.seq);
  return out;
}

/** Refetches the threads of roots and puts them into every loaded list:
 * those with unread replies alone into the unread one. */
export async function refreshThreads(
  queryClient: QueryClient,
  roots: string[],
  account: AbortSignal,
) {
  const { data, error, response } = await api.GET('/threads', {
    params: { query: { root: roots } },
    signal: account,
  });
  if (error) fail(error, response);
  account.throwIfAborted();
  for (const [key] of queryClient.getQueriesData<Pages>({ queryKey: chatKeys.threads })) {
    const fresh =
      key.at(-1) === 'unread' ? data.items.filter((t) => t.unreadCount > 0) : data.items;
    queryClient.setQueryData<Pages>(key, (pages) => pages && placed(pages, roots, fresh));
  }
}

/** The pages without the threads of roots, and with fresh in the place
 * their newest reply gives them: one older than every loaded thread
 * stays out while older pages are not loaded, where it belongs. */
export function placed(data: Pages, roots: string[], fresh: FollowedThread[]): Pages {
  const pages = data.pages.map((p) => ({
    ...p,
    items: p.items.filter((t) => !roots.includes(t.root.id)),
  }));
  for (const t of [...fresh].sort((a, b) => b.lastReplyId.localeCompare(a.lastReplyId))) {
    const older = (o: FollowedThread) => o.lastReplyId < t.lastReplyId;
    const page = pages.find((p) => p.items.some(older));
    if (page) page.items.splice(page.items.findIndex(older), 0, t);
    else if (!pages.at(-1)?.nextCursor) pages.at(-1)?.items.push(t);
  }
  return { ...data, pages };
}
