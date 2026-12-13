// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Whether realtime reaches the server. Queries stay fresh until an event
// makes them stale, so while the connection cannot be made nothing would
// refresh: after a few failed connects the page says so
// (RealtimeNotice) and refetches what it shows when the person comes back
// to the tab or the browser back online. Once realtime is back, each topic
// recovers what it missed from the server's history, and a topic that
// cannot, or that is subscribed for the first time after realtime was
// down, tells its listeners to refetch (resync, centrifuge.ts). Never on a
// timer: the browser does not poll.
import { type QueryClient, focusManager, onlineManager } from '@tanstack/react-query';

/** Failed connects in a row before the page counts realtime as down:
 * one or two are a restart of the server or a network change, which the
 * client rides out with what it recovers. */
export const failedConnectsBeforeDown = 3;

let failures = 0;
let down = false;
let outages = 0;
const listeners = new Set<() => void>();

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

/** A connect failed (the source's error before it is connected). */
export function connectFailed() {
  failures++;
  if (failures >= failedConnectsBeforeDown) set(true);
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

/** The connection is up. */
export function connectionUp() {
  failures = 0;
  set(false);
}

/** Forgets the failures, for tests. */
export function resetRealtimeStatus() {
  failures = 0;
  set(false);
}

/** Keeps the page's queries current while realtime is down: a return to
 * the tab or online refetches them, as no event will. */
export function refreshWhileRealtimeIsDown(queryClient: QueryClient): () => void {
  const refresh = () => {
    if (down) void queryClient.invalidateQueries();
  };
  const stops = [
    focusManager.subscribe((focused) => {
      if (focused) refresh();
    }),
    onlineManager.subscribe((online) => {
      if (online) refresh();
    }),
  ];
  return () => {
    for (const stop of stops) stop();
  };
}
