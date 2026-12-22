// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { toast } from '@data-insights-ai/ui';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { saysError } from '../../../ui/failedChanges';
import { useDismissCommandAnswer } from '../queries';

type TranslationResult = components['schemas']['TranslationResult'];

/** A translation the reader started of a message, or of the thread it
 * starts: shown beside it to them alone, kept in this browser's query
 * cache, never with the message. */
export type ShownTranslation = TranslationResult & { thread: boolean };

const translationKey = (messageId: string) => ['chat', 'translation', messageId] as const;

/** The translation shown under a message, undefined for none. */
export function useShownTranslation(messageId: string): ShownTranslation | undefined {
  return (
    useQuery<ShownTranslation | null>({
      queryKey: translationKey(messageId),
      queryFn: () => null,
      enabled: false,
      staleTime: Infinity,
    }).data ?? undefined
  );
}

/** Translates a message, or with `thread` its whole thread, into the
 * reader's language (`translateMessage`); the translation streams under
 * the message (or the thread's first message), which `rootId` names. */
export function useTranslateMessage() {
  const queryClient = useQueryClient();
  const dismissal = useDismissCommandAnswer();
  const { t } = useTranslation();
  return useMutation({
    mutationFn: async (input: {
      messageId: string;
      rootId: string;
      thread: boolean;
      language: string;
    }) => {
      const { data, error, response } = await api.POST('/messages/{messageId}/translations', {
        params: { path: { messageId: input.messageId } },
        body: { language: input.language, thread: input.thread },
      });
      if (error) fail(error, response);
      return data;
    },
    // The menu that asked is gone by now: said here, not where it was.
    onError: (error) => {
      saysError(error);
      toast({ title: t('agents.translation.failed') });
    },
    onSuccess: (result, input) => {
      // A new translation replaces the shown one, which stops: its answer
      // is deleted, so its call ends at its next flush and pays no more.
      const earlier = queryClient.getQueryData<ShownTranslation | null>(
        translationKey(input.rootId),
      );
      if (earlier?.answerId !== undefined && earlier.answerId !== result.answerId)
        dismissal.mutate(earlier.answerId);
      queryClient.setQueryData<ShownTranslation>(translationKey(input.rootId), {
        ...result,
        thread: input.thread,
      });
    },
  });
}

/** Hides a message's translation and deletes its answer at once. */
export function useHideTranslation(messageId: string) {
  const queryClient = useQueryClient();
  const dismissal = useDismissCommandAnswer();
  return (answerId: string | undefined) => {
    queryClient.setQueryData(translationKey(messageId), null);
    if (answerId !== undefined) dismissal.mutate(answerId);
  };
}
