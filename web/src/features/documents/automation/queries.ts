// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { acceptProposal, rejectProposal, useDecision } from '../../notify';
import { documentKeys } from '../queries';

export type DocumentEditList = components['schemas']['DocumentEditList'];
export type DocumentEdit = components['schemas']['DocumentEdit'];
export type DocumentEditChange = components['schemas']['DocumentEditChange'];

/** What automation suggests in a document and what it wrote there. */
export function useDocumentEdits(documentId: string) {
  return useQuery({
    queryKey: documentKeys.edits(documentId),
    staleTime: 0,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/channel-documents/{documentId}/edits', {
        params: { path: { documentId } },
      });
      if (error) fail(error, response);
      return data;
    },
  });
}

/** Accepts a suggestion as `edit` shows it, or rejects it. */
export function useDecideEdit(documentId: string) {
  const client = useQueryClient();
  return useDecision(async ({ edit, accept }: { edit: DocumentEdit; accept: boolean }) => {
    try {
      await (accept ? acceptProposal(edit.id, { digest: edit.digest }) : rejectProposal(edit.id));
    } finally {
      // Also after a refusal: it stands otherwise than shown.
      void client.invalidateQueries({ queryKey: documentKeys.edits(documentId) });
    }
  });
}

/** Puts back what an edit in effect changed; the open editors get it as
 * any other edit. */
export function useUndoEdit(documentId: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async (editId: string) => {
      const { error, response } = await api.POST(
        '/channel-documents/{documentId}/edits/{editId}/undo',
        { params: { path: { documentId, editId } } },
      );
      if (error) fail(error, response);
    },
    onSettled: () => client.invalidateQueries({ queryKey: documentKeys.edits(documentId) }),
  });
}
