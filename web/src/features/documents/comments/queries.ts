// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { documentKeys } from '../queries';

export type DocumentCommentList = components['schemas']['DocumentCommentList'];
type NewDocumentComment = components['schemas']['NewDocumentComment'];

interface Of {
  id: string;
  channelId: string;
}

/** The comments on a document, each with its words at the version named.
 * An edit of the words sends no event of its own, so whoever opens the
 * comments reads them anew. */
export function useDocumentComments(document: Of | undefined) {
  const { id = '', channelId = '' } = document ?? {};
  return useQuery({
    queryKey: documentKeys.commentsOn({ id, channelId }),
    enabled: document !== undefined,
    staleTime: 0,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/channel-documents/{documentId}/comments', {
        params: { path: { documentId: id } },
      });
      if (error) fail(error, response);
      return data;
    },
  });
}

export function useComment(document: Of) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async (body: NewDocumentComment) => {
      const { data, error, response } = await api.POST('/channel-documents/{documentId}/comments', {
        params: { path: { documentId: document.id } },
        body,
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: () => client.invalidateQueries({ queryKey: documentKeys.commentsOn(document) }),
  });
}
