// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Whether realtime reaches the server. Queries stay fresh until an event
// makes them stale, so while the connection cannot be made nothing would
// refresh: once it has been lost for a while the page says so
// (RealtimeNotice) and refetches what it shows when the person comes back
// to the tab or the browser back online. Once realtime is back, each topic
// recovers what it missed from the server's history, and a topic that
// cannot, or that is subscribed for the first time after realtime was
// down, tells its listeners to refetch (resync, centrifuge.ts); the reads
// that failed for want of a connection meanwhile run again. Never on a
// timer: the browser does not poll.
import { type QueryClient, focusManager, onlineManager } from '@tanstack/react-query';

import { tryNow } from '../api/keepTrying';
import { unanswered } from '../api/problem';

/** How long the connection may be lost before the page counts realtime
 * as down, read at every loss (tests move a fake clock past it). A Wi-Fi
 * switch, a VPN or a restart of the server is over within this, and the
 * client rides it out with what it recovers: the page says nothing of
 * it, however many attempts failed meanwhile. A count of failed attempts
 * would depend on the client's waits between them instead. */
export const downAfter = { ms: 10_000 };

let lostAt: number | undefined;
let clock: ReturnType<typeof setTimeout> | undefined;
let down = false;
let outages = 0;
const listeners = new Set<() => void>();
const upListeners = new Set<(again: boolean) => void>();
let wasUp = false;

function set(next: boolean) {
  if (down === next) return;
  down = next;
  if (next) outages++;
  for (const listener of listeners) listener();
}

/** Whether realtime is down, for useSyncExternalStore. */
export const realtimeDown = {
  subscribe: (listener: () => void) => {
    listeners.add(listener);
    return () => {
      listeners.delete(listener);
    };
  },
  get: () => down,
};

/** The connection is not up: it dropped, or an attempt to make it failed.
 * The first loss starts the clock; later ones while it runs add nothing,
 * except to notice a clock the browser held back (a tab in the
 * background). */
export function connectionLost() {
  const now = Date.now();
  lostAt ??= now;
  if (now - lostAt >= downAfter.ms) {
    set(true);
    return;
  }
  clock ??= setTimeout(
    () => {
      clock = undefined;
      set(true);
    },
    downAfter.ms - (now - lostAt),
  );
}

/** A mark of realtime's outages so far, taken when a topic is asked for;
 * taken while realtime is down, every later outageSince holds. */
export function outageMark(): number {
  return down ? -1 : outages;
}

/** Whether realtime was down since the mark: a topic first subscribed then
 * missed what happened between the page's read and its subscription. */
export function outageSince(mark: number): boolean {
  return outages !== mark;
}

function stopClock() {
  lostAt = undefined;
  clearTimeout(clock);
  clock = undefined;
}

/** The connection is up: the server is reachable again. */
export function connectionUp() {
  stopClock();
  set(false);
  for (const listener of upListeners) listener(wasUp);
  wasUp = true;
  tryNow();
}

/** The client stopped for good (its token refused, or closed): nothing
 * tries any more, so realtime is not down in the sense the notice and the
 * refresh on return mean. A new client starts the clock again. */
export function connectionStopped() {
  stopClock();
  set(false);
}

/** Forgets the losses, for tests. */
export function resetRealtimeStatus() {
  wasUp = false;
  stopClock();
  set(false);
}

/** Sends every read that still waits anew. */
function askAgain(queryClient: QueryClient) {
  const waiting = queryClient
    .getQueryCache()
    .findAll({ predicate: (q) => q.state.fetchStatus === 'fetching' });
  for (const query of waiting) {
    // A refetch joins a first load, which has nothing to show meanwhile,
    // rather than replace it. Silent: whoever waits for it gets the new one.
    if (query.state.data === undefined) void query.cancel({ silent: true });
    query.fetch(undefined, { cancelRefetch: true }).catch(() => undefined);
  }
}

/** Keeps the page's queries current while realtime cannot: while it is
 * down a return to the tab or online refetches them, as no event will;
 * and when the connection comes up or the browser online, the reads that
 * got no answer meanwhile run again, whose error would otherwise
 * stay on the page until a reload (a read the server refused stays). When
 * the connection comes back, so do the reads still waiting: the network
 * that dropped it may have taken their answers along, and the events they
 * read for are not told twice. */
export function keepQueriesCurrent(queryClient: QueryClient): () => void {
  const refresh = () => {
    if (down) void queryClient.invalidateQueries();
  };
  // Invalidated, the reads on the page run at once and the others when
  // a page shows them again.
  const unreached = {
    predicate: (q: { state: { status: string; error: unknown } }) =>
      q.state.status === 'error' && unanswered(q.state.error),
  };
  const retryUnreached = () => {
    if (queryClient.getQueryCache().findAll(unreached).length > 0)
      void queryClient.invalidateQueries(unreached);
  };
  const cameUp = (again: boolean) => {
    if (again) askAgain(queryClient);
    retryUnreached();
  };
  upListeners.add(cameUp);
  const stops = [
    focusManager.subscribe((focused) => {
      if (focused) refresh();
    }),
    onlineManager.subscribe((online) => {
      if (!online) return;
      refresh();
      retryUnreached();
    }),
    () => upListeners.delete(cameUp),
  ];
  return () => {
    for (const stop of stops) stop();
  };
}
