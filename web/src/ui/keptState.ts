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

/** What is kept by `key` now, for what runs beyond a component (a message
 * on its way, a draft being saved). */
export const readKept = (key: string): unknown => kept.get(key);

/** Keeps `value` by `key`, or forgets it with `undefined`; every component
 * that shows it renders. */
export function writeKept(key: string, value: unknown) {
  if (value === undefined) kept.delete(key);
  else kept.set(key, value);
  for (const listener of listeners) listener();
}

/**
 * State kept by `key` beyond its component: a composer the person
 * leaves and comes back to, or that the phone and desk layouts mount anew,
 * keeps what was written and chosen for the next message (the text, its
 * files, the time to send later, the priority). Setting `undefined` forgets it.
 */
export function useKeptState<T>(key: string): [T | undefined, (value: T | undefined) => void] {
  const value = useSyncExternalStore(subscribe, () => kept.get(key) as T | undefined);
  return [
    value,
    (next) => {
      writeKept(key, next);
    },
  ];
}

/** Forgets everything kept: when the account is forgotten (the composer
 * registers it), and between tests. */
export function resetKept() {
  kept.clear();
  for (const listener of listeners) listener();
}
