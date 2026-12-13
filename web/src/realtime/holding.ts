// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { QueryKey } from '@tanstack/react-query';

// Not a query: an event's "this one changed" for a list that has no read
// of one item, such as a search of people. Only the lists under the key
// that show it refetch, as a change of one person or conversation is no
// news to a page that does not show them (ADR 0032).

const holding = '~holding';

/** The lists under list that show id. */
export function holdingKey(list: QueryKey, id: string): QueryKey {
  return [holding, id, ...list];
}

/** The list key and id of a holdingKey, else undefined. */
export function holdingOf(key: QueryKey): { list: QueryKey; id: string } | undefined {
  const [first, id, ...list] = key;
  return first === holding && typeof id === 'string' ? { list, id } : undefined;
}

/** Whether a query's data shows id: an id is unique, so its text in the
 * data is the item. */
export function shows(data: unknown, id: string): boolean {
  return data !== undefined && JSON.stringify(data).includes(`"${id}"`);
}
