// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
/** The search of a tab of a conversation's details: the item to open in it
 * (an entry of the record). Its own module, so the router reads it without
 * loading the page. */
export const detailsSearch = (search: Record<string, unknown>): { item?: string } =>
  typeof search.item === 'string' ? { item: search.item } : {};
