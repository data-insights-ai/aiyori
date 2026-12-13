// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

/** The order of a search's results: newest first (the default) or the
 * best match first. */
export type SearchSort = 'newest' | 'relevance';

/** The search of the /search route: ?q=<words and filters>&sort=relevance,
 * the default order left out. Its own module, so the router reads it
 * without loading the results page. */
export function searchParams(search: Record<string, unknown>): { q?: string; sort?: 'relevance' } {
  return {
    ...(typeof search.q === 'string' ? { q: search.q } : {}),
    ...(search.sort === 'relevance' ? { sort: 'relevance' } : {}),
  };
}
