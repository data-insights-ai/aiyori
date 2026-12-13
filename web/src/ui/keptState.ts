// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useSyncExternalStore } from 'react';

/** What the composers keep by key, for this page's life. */
const kept = new Map<string, unknown>();
const listeners = new Set<() => void>();

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

/**
 * State kept by `key` beyond its component: a composer that the phone and
 * desk layouts mount anew, as a window resizes or a phone turns, keeps
 * what was chosen for the next message (the time to send later, the
 * priority). Setting `undefined` forgets it.
 */
export function useKeptState<T>(key: string): [T | undefined, (value: T | undefined) => void] {
  const value = useSyncExternalStore(subscribe, () => kept.get(key) as T | undefined);
  const set = (next: T | undefined) => {
    if (next === undefined) kept.delete(key);
    else kept.set(key, next);
    for (const listener of listeners) listener();
  };
  return [value, set];
}

/** Forgets everything kept: when the account is forgotten (the composer
 * registers it), and between tests. */
export function resetKept() {
  kept.clear();
  for (const listener of listeners) listener();
}
