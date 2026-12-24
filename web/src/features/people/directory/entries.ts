// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type QueryClient, queryOptions, useQueryClient } from '@tanstack/react-query';
import { useSyncExternalStore } from 'react';

import { batched } from '../../../api/batch';
import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { profileKeys } from '..';

type Entry = components['schemas']['DirectoryEntry'];

/** What an id resolves to: its entry, 'removed' for a deleted account,
 * null for an id of no account. */
type Found = Entry | 'removed' | null;

/** What one id resolves to; the ids of a task go out in one request of up
 * to 100 (identity.MaxDirectoryEntries). */
const load = batched<Entry | 'removed'>(async (ids) => {
  const { data, error, response } = await api.GET('/directory/entries', {
    params: { query: { id: ids } },
  });
  if (error) fail(error, response);
  const byId = new Map<string, Entry | 'removed'>(data.items.map((e) => [e.id, e]));
  for (const id of data.removed) byId.set(id, 'removed');
  return byId;
});

// Realtime keeps entries current (profile.updated invalidates them), so
// they never go stale by time and stay for the session.
const entryQuery = (id: string) =>
  queryOptions({
    queryKey: profileKeys.entry(id),
    queryFn: () => load(id),
    staleTime: Infinity,
    gcTime: Infinity,
  });

// What the server takes as an account id; anything else names nobody.
const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

const isEntryKey = (key: readonly unknown[]) => key[0] === 'profiles' && key[2] === 'entry';

/** Tells the screens that read entries when one arrives, and refetches an
 * entry an event invalidated: no observer of TanStack Query holds one, so
 * nothing else would. One per query client. */
type Watch = { version: number; subscribe: (listener: () => void) => () => void };
const watches = new WeakMap<QueryClient, Watch>();

function watch(queryClient: QueryClient): Watch {
  const known = watches.get(queryClient);
  if (known) return known;
  const listeners = new Set<() => void>();
  const created: Watch = {
    version: 0,
    subscribe: (listener) => {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
  };
  queryClient.getQueryCache().subscribe((event) => {
    if (event.type !== 'updated') return;
    const key = event.query.queryKey as readonly unknown[];
    if (!isEntryKey(key)) return;
    const { action } = event;
    if (action.type === 'invalidate') fetchEntry(queryClient, String(key[1]));
    if (action.type !== 'success' && action.type !== 'error') return;
    created.version++;
    for (const listener of listeners) listener();
  });
  watches.set(queryClient, created);
  return created;
}

function fetchEntry(queryClient: QueryClient, id: string) {
  queryClient.query(entryQuery(id)).catch(() => undefined);
}

/** Account id to what it resolves to, undefined until that has arrived. */
function useFound(): (id: string) => Found | undefined {
  const queryClient = useQueryClient();
  const watched = watch(queryClient);
  useSyncExternalStore(watched.subscribe, () => watched.version);
  return (id) => {
    if (!uuid.test(id)) return null;
    const state = queryClient.getQueryState<Found>(profileKeys.entry(id));
    // Asked for after this render, so the request names every id it reads.
    if (!state)
      queueMicrotask(() => {
        if (!queryClient.getQueryState(profileKeys.entry(id))) fetchEntry(queryClient, id);
      });
    return state?.data;
  };
}

/**
 * Account id to its directory entry, looked up by id as screens name
 * people: undefined until it has arrived, null for an id of no account or
 * a deleted one. A disabled account has an entry, marked `disabled`.
 */
export function useEntryLookup(): (id: string) => Entry | null | undefined {
  const found = useFound();
  return (id) => {
    const f = found(id);
    return f === 'removed' ? null : f;
  };
}

/** Reads the entries of accounts and waits for them, for a text that is
 * written once; an id of no account or a deleted one has none. It fails
 * when they cannot be read. */
export function useEntriesRead(): (ids: readonly string[]) => Promise<Map<string, Entry>> {
  const queryClient = useQueryClient();
  return async (ids) => {
    const known = ids.filter((id) => uuid.test(id));
    const found = await Promise.all(known.map((id) => queryClient.query(entryQuery(id))));
    return new Map(
      found.flatMap((f): [string, Entry][] => (f && f !== 'removed' ? [[f.id, f]] : [])),
    );
  };
}

/** Whether an account id is a deleted account's; false until known. */
export function useRemovedLookup(): (id: string) => boolean {
  const found = useFound();
  return (id) => found(id) === 'removed';
}
