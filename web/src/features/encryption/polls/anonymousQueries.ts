// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { Explained } from '../../../api/problem';
import { chatKeys, type Message, refetchShown } from '../../chat';
import { Conflict, Refused } from '../crypto';
import { encryptionKeys } from '../keys';
import { useEngine } from '../queries';
import { explained } from '../sealing';
import { wakeSender } from './sender';

/** This device's vote, read from the device alone: asking the server for
 * anything as the ballot goes would tell whose it is. */
export function useMyVote(message: Message, enabled: boolean) {
  const engine = useEngine();
  return useQuery({
    queryKey: encryptionKeys.anonymousVote(message.id),
    enabled: enabled && engine !== undefined,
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
      await engine.voteAnonymously(message.channelId, message.id, choice).catch((e: unknown) => {
        if (e instanceof Conflict) throw new Explained('encryption.poll.anonymous.conflict');
        if (e instanceof Refused && e.status === 403) throw new Explained('chat.poll.forbidden');
        if (e instanceof Error && e.name === 'CannotVote')
          throw new Explained('encryption.poll.anonymous.cannotVote');
        throw explained(message.channelId, e);
      });
      wakeSender();
    },
    onSettled: () =>
      queryClient.invalidateQueries({ queryKey: encryptionKeys.anonymousVote(message.id) }),
    onSuccess: () => refetchShown(queryClient, message),
  });
}

/** The closed poll as this device counts it, under the message's key:
 * poll.closed makes it stale with the message. */
export function useCount(message: Message, enabled: boolean) {
  const engine = useEngine();
  return useQuery({
    queryKey: [...chatKeys.message(message.id), 'anonymousBallots'],
    enabled: enabled && engine !== undefined,
    queryFn: () => engine?.countAnonymousBallots(message.channelId, message.id),
  });
}
