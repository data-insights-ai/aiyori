// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Keyset paging as the server does it: sorted by a key and the id, the
// cursor carries the list it was made for and the last item's key and id
// (opaque to the app), so a page goes on behind it even when that item is
// gone meanwhile, and another list's cursor is refused.

const compare = (a: string, b: string) => (a < b ? -1 : a > b ? 1 : 0);

const encode = (list: string, key: string, id: string) =>
  btoa(encodeURIComponent(JSON.stringify([list, key, id])));

function decode(cursor: string, list: string): [string, string] | undefined {
  try {
    const parsed: unknown = JSON.parse(decodeURIComponent(atob(cursor)));
    if (
      Array.isArray(parsed) &&
      parsed.length === 3 &&
      parsed.every((p) => typeof p === 'string') &&
      parsed[0] === list
    )
      return [parsed[1] as string, parsed[2] as string];
  } catch {
    return undefined;
  }
  return undefined;
}

/** One page of the items of `list` by key (descending when desc), as the
 * query asks (cursor, limit); undefined for a cursor the mock did not
 * give for that list. */
export function keysetPage<T extends { id: string }>(
  all: readonly T[],
  key: (item: T) => string,
  query: { get: (name: 'cursor' | 'limit') => string | null },
  { list, desc = false }: { list: string; desc?: boolean },
): { items: T[]; nextCursor?: string } | undefined {
  const limit = Math.min(Number(query.get('limit') ?? '50') || 50, 200);
  const sign = desc ? -1 : 1;
  const order = (a: T, b: T) => sign * (compare(key(a), key(b)) || compare(a.id, b.id));
  let rest = [...all].sort(order);
  const cursor = query.get('cursor');
  if (cursor !== null) {
    const after = decode(cursor, list);
    if (!after) return undefined;
    rest = rest.filter((t) => sign * (compare(key(t), after[0]) || compare(t.id, after[1])) > 0);
  }
  const items = rest.slice(0, limit);
  const last = items.at(-1);
  return rest.length > limit && last
    ? { items, nextCursor: encode(list, key(last), last.id) }
    : { items };
}

/** One page of items that stand in the server's order already, as the query
 * asks; the cursor names the last item of the page before. */
export function pageInOrder<T>(
  all: readonly T[],
  idOf: (item: T) => string,
  query: { get: (name: 'cursor' | 'limit') => string | null },
  size = 50,
): { items: T[]; nextCursor?: string } {
  const cursor = query.get('cursor');
  const start = cursor === null ? 0 : all.findIndex((i) => idOf(i) === cursor) + 1;
  const end = start + (Number(query.get('limit')) || size);
  const items = all.slice(start, end);
  const last = items.at(-1);
  return end < all.length && last ? { items, nextCursor: idOf(last) } : { items };
}
