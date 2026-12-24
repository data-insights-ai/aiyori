// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

/** What an infinite query of a list read a page at a time starts from and
 * goes on with: each page names the cursor of the next. */
export const byCursor = {
  initialPageParam: undefined as string | undefined,
  getNextPageParam: (page: { nextCursor?: string }) => page.nextCursor,
};

/** The query of the page a cursor names, the first without one. */
export const pageAt = (cursor: string | undefined, limit = 200) => ({
  limit,
  ...(cursor && { cursor }),
});
