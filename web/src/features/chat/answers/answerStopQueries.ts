// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import { useMe } from '../../identity';
import { useChannel } from '..';

/** How a person stops an assistant's answer that is still going. */
export type Stop = 'cancel' | 'takeOver';

/** Cancels an answer, or takes it over; its "answer.updated" event
 * refetches the thread, so nothing is cached from the response. */
export function useStopAnswer(answerId: string) {
  return useMutation({
    mutationFn: async (how: Stop) => {
      const params = { params: { path: { answerId } } };
      const { error, response } =
        how === 'cancel'
          ? await api.POST('/assistant-answers/{answerId}/cancel', params)
          : await api.POST('/assistant-answers/{answerId}/take-over', params);
      if (error) fail(error, response);
    },
  });
}

/** Whether the caller may stop an answer in the channel: the person it is
 * for, and outside a direct conversation its owners and the workspace's
 * admins, as the server decides. */
export function useMayStop(channelId: string, forId: string | undefined): boolean {
  const me = useMe().data;
  const channel = useChannel(channelId).data;
  if (!me) return false;
  if (forId === me.id) return true;
  return (
    channel !== undefined &&
    channel.kind !== 'direct' &&
    (channel.role === 'owner' || me.role === 'admin')
  );
}
