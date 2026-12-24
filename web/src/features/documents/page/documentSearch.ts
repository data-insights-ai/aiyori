// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
/** What stands beside a document's text: the comments in its thread, with
 * one to point out, or its versions. Its own module, so the router reads
 * it without loading the page. */
export interface DocumentSearch {
  beside?: 'comments' | 'versions';
  comment?: string;
}

export const documentSearch = (search: Record<string, unknown>): DocumentSearch => ({
  ...(search.beside === 'comments' || search.beside === 'versions'
    ? { beside: search.beside }
    : {}),
  ...(typeof search.comment === 'string' ? { comment: search.comment } : {}),
});
