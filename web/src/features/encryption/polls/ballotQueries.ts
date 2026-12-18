// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { Explained, fail } from '../../../api/problem';
import { chatKeys, type Message, refetchShown } from '../../chat';
import { Conflict, Refused } from '../crypto';
import { useEngine } from '../queries';
import { explained } from '../sealing';
import { type SealedPollShape, tally } from './tally';

/** The most ballots one page lists (the API's). */
const page = 200;

async function listed(messageId: string) {
  const items: { userId: string; ciphertext: string }[] = [];
  let cursor: string | undefined;
  do {
    const { data, error, response } = await api.GET('/messages/{messageId}/ballots', {
      params: { path: { messageId }, query: { limit: page, ...(cursor ? { cursor } : {}) } },
    });
    if (error) fail(error, response);
    items.push(...data.items);
    cursor = data.nextCursor;
  } while (cursor);
  return items;
}

/** A sealed poll's ballots as this device opens and tallies them, under
 * the message's key: interaction.answered and poll.closed make it stale
 * with the message. */
export function useTally(message: Message, poll: SealedPollShape) {
  const engine = useEngine();
  return useQuery({
    queryKey: [...chatKeys.message(message.id), 'ballots'],
    enabled: engine !== undefined,
    queryFn: async () => {
      if (!engine) throw new Error('nobody is signed in');
      const items = await listed(message.id);
      const opened = await engine.openBallots(
        message.channelId,
        message.ciphertext ?? '',
        items.map((b) => b.ciphertext),
      );
      return tally(
        poll,
        items.map((b, i) => ({ ...b, opened: opened[i] ?? { state: 'unopened' } })),
      );
    },
  });
}

/** Seals and casts the caller's ballot; replace where they voted on a
 * changeable poll. */
export function useCastBallot(message: Message) {
  const engine = useEngine();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ choice, replace }: { choice: string[]; replace: boolean }) => {
      if (!engine) throw new Error('nobody is signed in');
      await engine
        .castBallot(message.channelId, message.id, choice, replace)
        .catch((e: unknown) => {
          // The poll closed, or took a ballot from this person meanwhile.
          if (e instanceof Conflict) throw new Explained('chat.poll.conflict');
          if (e instanceof Refused && e.status === 403) throw new Explained('chat.poll.forbidden');
          throw explained(message.channelId, e);
        });
    },
    onSuccess: () => refetchShown(queryClient, message),
  });
}

/** Closes a sealed poll as its sender or a channel owner; readers hear
 * poll.closed. */
export function useCloseSealedPoll(message: Message) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async () => {
      const { error, response } = await api.POST('/messages/{messageId}/sealed-poll/close', {
        params: { path: { messageId: message.id } },
      });
      if (error) fail(error, response);
    },
    onSuccess: () => refetchShown(queryClient, message),
  });
}
