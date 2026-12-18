// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { type Message, plainOnly, refetchShown } from '..';

export type Interaction = NonNullable<Message['interaction']>;
export type UIComponent = components['schemas']['InteractiveComponent'];
export type FieldValues = components['schemas']['InteractionValues'];

/** Answers a message's buttons and form as the caller; `replace` changes
 * their vote on a poll whose votes are changeable. What shows the message
 * refetches, as for a reaction. Others hear of it through
 * interaction.answered. */
export function useAnswerInteraction(message: Message) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({
      action,
      values,
      replace,
    }: {
      action: string;
      values: FieldValues;
      replace?: boolean;
    }) => {
      // The server reads the answers: only in a plain channel.
      await plainOnly(queryClient, message.channelId);
      const { data, error, response } = await api.POST(
        '/messages/{messageId}/interaction/answers',
        {
          params: { path: { messageId: message.id } },
          body: { action, values, ...(replace ? { replace } : {}) },
        },
      );
      if (error) fail(error, response);
      return data;
    },
    onSuccess: () => refetchShown(queryClient, message),
  });
}
