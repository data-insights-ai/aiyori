// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { Explained } from '../../../api/problem';
import { chatKeys, type Message, refetchShown } from '../../chat';
import { Conflict, Refused } from '../crypto';
import { encryptionKeys } from '../keys';
import { useEngine } from '../queries';
import { explained } from '../sealing';
import { wakeSender } from './sender';

/** This device's vote, read from the device alone: asking the server for
 * anything as the ballot goes would tell whose it is. Read again once the
 * poll's time passed, as one on its way is late then. */
export function useMyVote(message: Message, passed: boolean) {
  const engine = useEngine();
  return useQuery({
    queryKey: [...encryptionKeys.anonymousVote(message.id), passed],
    enabled: engine !== undefined,
    placeholderData: keepPreviousData,
    queryFn: () => engine?.myAnonymousVote(message.channelId, message.id),
  });
}

/** Votes, or changes the vote: the server is asked for the token now, and
 * gets the ballot later (sender.ts). */
export function useVoteAnonymously(message: Message) {
  const engine = useEngine();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ choice }: { choice: string[] }) => {
      if (!engine) throw new Error('nobody is signed in');
      const asked = await engine
        .voteAnonymously(message.channelId, message.id, choice)
        .catch((e: unknown) => {
          if (e instanceof Conflict) throw new Explained('encryption.poll.anonymous.conflict');
          if (e instanceof Refused && e.status === 403) throw new Explained('chat.poll.forbidden');
          if (e instanceof Error && e.name === 'CannotVote')
            throw new Explained('encryption.poll.anonymous.cannotVote');
          throw explained(message.channelId, e);
        });
      wakeSender();
      return asked;
    },
    onSettled: () =>
      queryClient.invalidateQueries({ queryKey: encryptionKeys.anonymousVote(message.id) }),
    // Only after the token's request, which named the voter anyway. A
    // changed vote asks the server for nothing: a request with the session
    // now, and a ballot of a higher revision within the hour, would tell
    // who changed their mind.
    onSuccess: (asked) => (asked ? refetchShown(queryClient, message) : undefined),
  });
}

/** The code of the poll this device was shown, from the device alone;
 * null without the poll's keys. */
export function usePollCode(message: Message, enabled: boolean) {
  const engine = useEngine();
  return useQuery({
    queryKey: encryptionKeys.anonymousPollCode(message.id),
    enabled: enabled && engine !== undefined,
    queryFn: async () => (await engine?.anonymousPollCode(message.channelId, message.id)) ?? null,
  });
}

/** The closed poll as this device counts it, under the message's key:
 * poll.closed makes it stale with the message. The count finds this
 * device's own ballot in the box, so its vote is read again. */
export function useCount(message: Message, enabled: boolean) {
  const engine = useEngine();
  const queryClient = useQueryClient();
  return useQuery({
    queryKey: [...chatKeys.message(message.id), 'anonymousBallots'],
    enabled: enabled && engine !== undefined,
    queryFn: async () => {
      const count = await engine?.countAnonymousBallots(message.channelId, message.id);
      void queryClient.invalidateQueries({ queryKey: encryptionKeys.anonymousVote(message.id) });
      return count;
    },
  });
}
