// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useInfiniteQuery } from '@tanstack/react-query';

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
