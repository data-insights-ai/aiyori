// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import { chatKeys, type Message, refetchShown } from '..';
import type { Interaction } from '../forms';

export type Poll = NonNullable<Interaction['poll']>;

/** The most votes one read lists; the rest of an option's voters are
 * counted, not named. */
const votersPage = 200;

/** Who chose what on a poll with open ballots, under the message's key:
 * interaction.answered and poll.closed make it stale with the message. */
export function useVotes(message: Message, enabled: boolean) {
  return useQuery({
    queryKey: [...chatKeys.message(message.id), 'votes'],
    enabled,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/messages/{messageId}/interaction/answers', {
        params: { path: { messageId: message.id }, query: { limit: votersPage } },
      });
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** Closes a poll as its sender or a channel owner; readers hear
 * poll.closed. */
export function useClosePoll(message: Message) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async () => {
      const { data, error, response } = await api.PATCH('/messages/{messageId}/interaction', {
        params: { path: { messageId: message.id } },
        body: { closed: true },
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: () => refetchShown(queryClient, message),
  });
}
