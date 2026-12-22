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
    keepAt(key, next);
  };
  return [value, set];
}

/** What is kept by `key` now: for what goes on after its component is
 * gone, such as the end of a save. */
export function keptAt(key: string): unknown {
  return kept.get(key);
}

/** Keeps `next` by `key`; undefined forgets what was kept. */
export function keepAt(key: string, next: unknown): void {
  if (next === undefined) kept.delete(key);
  else kept.set(key, next);
  for (const listener of listeners) listener();
}

/** Forgets everything kept: when the account is forgotten (the composer
 * registers it), and between tests. */
export function resetKept() {
  kept.clear();
  for (const listener of listeners) listener();
}
