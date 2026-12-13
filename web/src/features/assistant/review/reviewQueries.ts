// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';

export type AnswerPreview = components['schemas']['AssistantAnswerPreview'];

const previewKey = (answerId: string) => ['assistant', 'answer-preview', answerId] as const;

/** The answer held for the caller, with the text only they read; off for
 * anyone else, whom the api answers 404. */
export function useAnswerPreview(answerId: string, mine: boolean) {
  return useQuery({
    queryKey: previewKey(answerId),
    enabled: mine,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/assistant-answers/{answerId}/preview', {
        params: { path: { answerId } },
      });
      if (error) fail(error, response);
      return data;
    },
  });
}

/** Posts the held answer (post) or keeps it, for exactly the text shown;
 * the answer's own update reaches the conversation as answer.updated. */
export function useDecideAnswerPreview(preview: AnswerPreview) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (post: boolean) => {
      const { data, error, response } = await api.PUT(
        '/assistant-answers/{answerId}/preview/decision',
        {
          params: { path: { answerId: preview.answerId } },
          body: { post, textHash: preview.textHash },
        },
      );
      if (error) fail(error, response);
      return data;
    },
    onSuccess: (data) => {
      queryClient.setQueryData(previewKey(preview.answerId), data);
    },
  });
}
