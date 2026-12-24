// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useInfiniteQuery, useQuery } from '@tanstack/react-query';

import { api } from '../../api/client';
import { fail } from '../../api/problem';
import type { components } from '../../api/schema.gen';
import { chatKeys } from '../chat';
import type { SearchSort } from './searchParams';

export type SearchResult = components['schemas']['SearchResult'];
export type SearchText = components['schemas']['SearchText'];

// Under chatKeys.search: a resync, an edit or delete of a message,
// retention and an import refetch it (chat/realtime.ts, compliance), and
// changes of documents and the record (their realtime.ts).
const searchKey = (q: string, sort: SearchSort) => [...chatKeys.search, q, sort] as const;

/** The results of a search in the order asked for; more pages load on
 * demand. */
export function useSearchMessages(q: string, sort: SearchSort) {
  return useInfiniteQuery({
    queryKey: searchKey(q, sort),
    // No event says that a new message matches: a search opened again asks.
    staleTime: 0,
    enabled: q.trim() !== '',
    initialPageParam: undefined as string | undefined,
    queryFn: async ({ pageParam }) => {
      const query = pageParam === undefined ? { q, sort } : { q, sort, cursor: pageParam };
      const { data, error, response } = await api.GET('/search/messages', { params: { query } });
      if (error) fail(error, response);
      return data;
    },
    getNextPageParam: (page) => page.nextCursor,
  });
}

/** The q of a route's search, "" without one. */
export function queryOf(search: unknown): string {
  return typeof search === 'object' &&
    search !== null &&
    'q' in search &&
    typeof search.q === 'string'
    ? search.q
    : '';
}

/** The live block `query`'s results. Not under chatKeys.search: each read
 * embeds the question at the reader's cost, so an edit anywhere does not
 * ask again; a message taken away does (realtime.ts). */
export const workspaceSearchKey = ['search', 'workspace'] as const;

/** The question asked last, answered or not. */
let last: Promise<unknown> = Promise.resolve();

/** Asks once the one before is answered: the server embeds one question of
 * a person at a time and answers another by words alone. */
function inTurn<T>(ask: () => Promise<T>): Promise<T> {
  const turn = last.then(ask);
  last = turn.catch(() => undefined);
  return turn;
}

/** The messages that answer a question by meaning and by words, as the
 * reader's own search; asked anew when a page opens it. */
export function useWorkspaceSearch(q: string, limit: number | undefined) {
  return useQuery({
    queryKey: [...workspaceSearchKey, q, limit],
    staleTime: 60_000,
    queryFn: ({ signal }) =>
      inTurn(async () => {
        signal.throwIfAborted();
        const { data, error, response } = await api.GET('/search/workspace', {
          params: { query: limit === undefined ? { q } : { q, limit } },
          signal,
        });
        if (error) fail(error, response);
        return data;
      }),
  });
}

export type SearchProblem = components['schemas']['WorkspaceSearchProblem'];
