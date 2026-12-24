// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import { documentKeys } from '../queries';

/** The versions kept of a document, the newest first, a page at a time;
 * read anew when opened, since only the open page hears of new ones. */
export function useVersions(documentId: string) {
  return useInfiniteQuery({
    queryKey: documentKeys.versions(documentId),
    staleTime: 0,
    initialPageParam: undefined as string | undefined,
    queryFn: async ({ pageParam }) => {
      const { data, error, response } = await api.GET('/channel-documents/{documentId}/versions', {
        params: {
          path: { documentId },
          query: { limit: 50, ...(pageParam && { cursor: pageParam }) },
        },
      });
      if (error) fail(error, response);
      return data;
    },
    getNextPageParam: (page) => page.nextCursor,
  });
}

/** One version with its text, which never changes. */
export function useVersion(documentId: string, version: number) {
  return useQuery({
    queryKey: documentKeys.version(documentId, version),
    staleTime: Number.POSITIVE_INFINITY,
    queryFn: async () => {
      const { data, error, response } = await api.GET(
        '/channel-documents/{documentId}/versions/{version}',
        { params: { path: { documentId, version } } },
      );
      if (error) fail(error, response);
      return data;
    },
  });
}

/** Writes a version's text into the document again; the open editors get
 * it as any other edit. */
export function useRestoreVersion(documentId: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async (version: number) => {
      const { data, error, response } = await api.POST(
        '/channel-documents/{documentId}/versions/{version}/restore',
        { params: { path: { documentId, version } } },
      );
      if (error) fail(error, response);
      return data;
    },
    onSuccess: () =>
      client.invalidateQueries({ queryKey: documentKeys.versions(documentId), exact: true }),
  });
}
