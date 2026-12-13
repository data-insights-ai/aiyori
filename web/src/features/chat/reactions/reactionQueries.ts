// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import { type Message, reactionKeys, useChannel } from '..';
import { voiceIn } from '../channels';

export type Reaction = Message['reactions'][number];

/** Adds or takes back the caller's emoji on a message; what shows the
 * message refetches. */
export function useToggleReaction(message: Message) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ emoji, on }: { emoji: string; on: boolean }) => {
      const params = { path: { messageId: message.id, emoji } };
      const { error, response } = on
        ? await api.PUT('/messages/{messageId}/reactions/{emoji}', { params })
        : await api.DELETE('/messages/{messageId}/reactions/{emoji}', { params });
      if (error) fail(error, response);
    },
    onSuccess: () =>
      Promise.all(
        reactionKeys(message).map((queryKey) => queryClient.invalidateQueries({ queryKey })),
      ),
  });
}

/** Whether the caller may react in a channel: a member, while it is
 * neither archived nor end-to-end encrypted (its reactions would tell
 * the server what the encrypted text keeps from it). The channel comes
 * from the cache the page filled. */
export function useCanReact(channelId: string): boolean {
  const channel = useChannel(channelId);
  return (
    channel.data?.role !== undefined &&
    !channel.data.archived &&
    !channel.data.encrypted &&
    voiceIn(channel.data).react
  );
}
