// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type QueryClient, type QueryKey, hashKey } from '@tanstack/react-query';

import {
  chatKeys,
  followPositions,
  newestOf,
  positionsOf,
  refetchNewestMessages,
  refetchNewestReplies,
  refetchStreamed,
  streamedOf,
} from '../features/chat';
import { billingKeys } from '../features/assistant';
import { notifyKeys } from '../features/notify';
import { auditKeys } from '../features/audit';
import { workspaceKeys } from '../features/workspace';
import { holdingOf, shows } from './holding';

/** Keys whose refetch is costly: following the positions of the
 * conversations and followed threads asks syncChanges and refetches what
 * moved, and every message makes them stale; the inbox sums up the
 * notifications; the followed threads, when they load whole, count the
 * unread replies of every thread a person follows, thousands after an
 * import; the AI usage sums up the
 * month's runs, and every run that ends makes it stale; the statistics sum
 * up weeks of messages, and every message makes them stale; the audit log
 * reloads its pages, and nearly every change records an entry. Their refetches
 * wait for the window to close, so a burst of events costs one. */
const costly = new Set([
  hashKey(chatKeys.mine),
  hashKey(notifyKeys.inbox),
  hashKey(chatKeys.threads),
  hashKey(billingKeys.allUsage),
  hashKey(workspaceKeys.statistics),
  hashKey(auditKeys.events),
]);

/** How long costly refetches wait (ms), and how often at most the newest
 * page of the conversation or thread on screen refetches (ms). Tests shorten them. */
export const invalidatorSettings = { costlyWindowMs: 1000, newestEveryMs: 500 };

type Invalidate = (queryKey: QueryKey) => void;

/** Keys that wait for a window, refetched once when it closes. */
function windowed(invalidate: Invalidate, windowMs: () => number) {
  const keys = new Map<string, QueryKey>();
  let timer: ReturnType<typeof setTimeout> | undefined;
  return (hash: string, key: QueryKey) => {
    keys.set(hash, key);
    timer ??= setTimeout(() => {
      timer = undefined;
      const all = [...keys.values()];
      keys.clear();
      for (const k of all) invalidate(k);
    }, windowMs());
  };
}

/**
 * Collects the keys events make stale and refetches each once: the others
 * at the end of the current task (one event often reaches two listeners of
 * a topic, the sidebar and the open page), the costly ones once per window,
 * at most `windowMs` after the first event. A resync waits for the window too: after a reconnect every
 * followed topic, one per conversation, asks for one in a task of its own,
 * and each would refetch every open query of whole features. The newest
 * page of the conversation on screen refetches at once and then at most
 * once per `everyMs`: a busy conversation's messages show within that,
 * and cost at most two reads a second however many come.
 */
export function createInvalidator(
  invalidate: Invalidate,
  windowMs: () => number,
  everyMs: () => number = () => invalidatorSettings.newestEveryMs,
) {
  const soon = new Map<string, QueryKey>();
  let soonQueued = false;
  const later = windowed(invalidate, windowMs);
  const last = new Map<string, number>();
  const due = new Set<string>();
  // The newest page at once, unless it was read within everyMs: then once
  // more when that has passed, whatever came meanwhile.
  const newest = (hash: string, key: QueryKey) => {
    if (due.has(hash) || soon.has(hash)) return;
    const wait = (last.get(hash) ?? -Infinity) + everyMs() - Date.now();
    if (wait <= 0) {
      last.set(hash, Date.now());
      soon.set(hash, key);
      return;
    }
    due.add(hash);
    setTimeout(() => {
      due.delete(hash);
      last.set(hash, Date.now());
      invalidate(key);
    }, wait);
  };
  return (keys: readonly QueryKey[], resync = false) => {
    for (const key of keys) {
      const hash = hashKey(key);
      if (resync || costly.has(hash) || positionsOf(key) !== undefined) later(hash, key);
      else if (newestOf(key) !== undefined) newest(hash, key);
      else soon.set(hash, key);
    }
    if (soon.size > 0 && !soonQueued) {
      soonQueued = true;
      queueMicrotask(() => {
        soonQueued = false;
        const all = [...soon.values()];
        soon.clear();
        for (const key of all) invalidate(key);
      });
    }
  };
}

const perClient = new WeakMap<QueryClient, (keys: readonly QueryKey[], resync?: boolean) => void>();

/** The invalidator of a query client, made on first use. */
export function invalidatorOf(queryClient: QueryClient) {
  let invalidator = perClient.get(queryClient);
  if (!invalidator) {
    invalidator = createInvalidator(
      (queryKey) => {
        void refetch(queryClient, queryKey);
      },
      () => invalidatorSettings.costlyWindowMs,
    );
    perClient.set(queryClient, invalidator);
  }
  return invalidator;
}

/** Refetches one key: the newest page of a channel or a thread, one streamed message
 * patched into its pages, the entries of the conversations that moved, the
 * lists that show one changed item (holdingKey), or a query. */
function refetch(queryClient: QueryClient, queryKey: QueryKey) {
  const followed = positionsOf(queryKey);
  if (followed !== undefined) return followPositions(queryClient, followed);
  const held = holdingOf(queryKey);
  if (held)
    return queryClient.invalidateQueries({
      queryKey: held.list,
      predicate: (q) => shows(q.state.data, held.id),
    });
  const newest = newestOf(queryKey);
  if (newest)
    return 'rootId' in newest
      ? refetchNewestReplies(queryClient, newest.rootId)
      : refetchNewestMessages(queryClient, newest.channelId);
  const streamed = streamedOf(queryKey);
  if (streamed) return refetchStreamed(queryClient, streamed.channelId, streamed.messageId);
  return invalidateEvenLoading(queryClient, queryKey);
}

/** Invalidates the queries under queryKey, and those still in their first
 * load once more after it: TanStack joins a refetch to a first load rather
 * than cancel it, as there is nothing to show meanwhile, and that load may
 * answer from before the event. Its success then clears the mark, so the
 * change would show only on the next event (a failed answer on a thread
 * just opened). */
async function invalidateEvenLoading(queryClient: QueryClient, queryKey: QueryKey) {
  const loading = queryClient
    .getQueryCache()
    .findAll({ queryKey })
    .some((q) => q.state.data === undefined && q.state.fetchStatus === 'fetching');
  await queryClient.invalidateQueries({ queryKey });
  if (loading) await queryClient.invalidateQueries({ queryKey });
}
