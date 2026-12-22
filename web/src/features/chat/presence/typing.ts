// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useCallback, useRef, useSyncExternalStore } from 'react';

import { api } from '../../../api/client';
import type { RealtimeEvent } from '../../../realtime/contract';

/** How long "is typing" shows after the last typing event. The server
 * sends one at most every 3 seconds while someone types. */
export const typingShownFor = 6000;
/** The shortest time between two typing calls of this page. */
const typingInterval = 3000;

// Who types where. The event is the whole news here, so it lives in this
// store, not in the query cache: it is never fetched and ends by itself.
const where = (channelId: string, threadRootId?: string) => `${channelId}|${threadRootId ?? ''}`;
const timers = new Map<string, Map<string, ReturnType<typeof setTimeout>>>();
const snapshots = new Map<string, string[]>();
const listeners = new Set<() => void>();
const none: string[] = [];

function changed(key: string) {
  snapshots.set(key, [...(timers.get(key)?.keys() ?? [])]);
  for (const listener of listeners) listener();
}

function stop(key: string, userId: string) {
  const people = timers.get(key);
  const timer = people?.get(userId);
  if (!people || timer === undefined) return;
  clearTimeout(timer);
  people.delete(userId);
  changed(key);
}

/** Feeds a realtime event: typing.started shows its person, until the
 * time is up or a message of theirs arrives there. */
export function typingEvent(event: RealtimeEvent) {
  const { channelId, userId } = event;
  if (!channelId || !userId) return;
  const key = where(channelId, event.threadRootId);
  if (event.type === 'message.posted') {
    stop(key, userId);
    return;
  }
  if (event.type !== 'typing.started') return;
  const people = timers.get(key) ?? new Map<string, ReturnType<typeof setTimeout>>();
  timers.set(key, people);
  const known = people.get(userId);
  if (known !== undefined) clearTimeout(known);
  people.set(
    userId,
    setTimeout(() => {
      stop(key, userId);
    }, typingShownFor),
  );
  if (known === undefined) changed(key);
}

/** Forgets everyone typing; tests start clean with it. */
export function resetTyping() {
  for (const people of timers.values()) for (const timer of people.values()) clearTimeout(timer);
  timers.clear();
  snapshots.clear();
}

/** The people typing in a channel, or in one of its threads. */
export function useTyping(channelId: string, threadRootId?: string): string[] {
  const key = where(channelId, threadRootId);
  return useSyncExternalStore(
    (listener) => {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
    () => snapshots.get(key) ?? none,
  );
}

/** Tells the channel that the caller types, at most every typingInterval,
 * as the server allows. */
export function useTypingSender(channelId: string, threadRootId?: string) {
  const last = useRef(0);
  const typing = useCallback(() => {
    const now = Date.now();
    if (now - last.current < typingInterval) return;
    last.current = now;
    // A signal that did not get through is not worth telling anyone.
    api
      .POST('/channels/{channelId}/typing', {
        params: { path: { channelId } },
        body: threadRootId === undefined ? {} : { threadRootId },
      })
      .catch(() => undefined);
  }, [channelId, threadRootId]);
  return typing;
}
