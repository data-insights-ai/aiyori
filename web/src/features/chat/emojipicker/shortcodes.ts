// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useQuery } from '@tanstack/react-query';

/** The standard emoji by their short codes, as Mattermost and Slack name
 * them (`+1`, `thumbsup`, `joy_cat`), GitHub's names besides. */
export interface ShortCodes {
  /** A short code to its emoji. */
  byName: ReadonlyMap<string, string>;
  /** Every emoji with its names, the first its own, in Unicode's order. */
  rows: readonly (readonly string[])[];
}

/** One emoji a short code search found. */
export interface ShortCodeMatch {
  char: string;
  name: string;
}

/**
 * The list the server reads too (internal/chat/reactions/emojidata, from
 * emojibase-data, MIT), loaded with its own chunk on first use, so the
 * first page does not carry it.
 */
async function load(): Promise<ShortCodes> {
  const data: unknown = (
    await import('../../../../../internal/chat/reactions/emojidata/shortcodes.json')
  ).default;
  const rows = (data as string[][]).filter((r) => r.length > 1);
  const byName = new Map<string, string>();
  for (const [char, ...names] of rows) {
    for (const n of names) if (char !== undefined && !byName.has(n)) byName.set(n, char);
  }
  return { byName, rows };
}

/** The short codes once loaded; undefined until then. */
export function useShortCodes(): ShortCodes | undefined {
  return useQuery({
    queryKey: ['chat', 'emoji', 'shortcodes'],
    queryFn: load,
    staleTime: Infinity,
    gcTime: Infinity,
  }).data;
}

/**
 * The emoji whose short codes hold `query`, those starting with it first,
 * at most `limit`; each under the name that matched.
 */
export function searchShortCodes(
  codes: ShortCodes,
  query: string,
  limit: number,
): ShortCodeMatch[] {
  const q = query.toLowerCase();
  const starts: ShortCodeMatch[] = [];
  const holds: ShortCodeMatch[] = [];
  for (const [char, ...names] of codes.rows) {
    if (char === undefined || starts.length >= limit) break;
    const first = names.find((n) => n.startsWith(q));
    if (first !== undefined) starts.push({ char, name: first });
    else if (holds.length < limit) {
      const any = names.find((n) => n.includes(q));
      if (any !== undefined) holds.push({ char, name: any });
    }
  }
  return [...starts, ...holds].slice(0, limit);
}
