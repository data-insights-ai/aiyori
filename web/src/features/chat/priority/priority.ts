// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { chatKeys, type Message } from '..';

/** How pressing a thread's first message is, and whether it asks its
 * readers to acknowledge it. */
export type MessagePriority = components['schemas']['MessagePriority'];

/** Acknowledges a message that asks for it, or takes that back. */
export function useAcknowledge() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ message, on }: { message: Message; on: boolean }) => {
      const params = { params: { path: { messageId: message.id } } };
      const { error, response } = on
        ? await api.PUT('/messages/{messageId}/acknowledgement', params)
        : await api.DELETE('/messages/{messageId}/acknowledgement', params);
      if (error) fail(error, response);
    },
    onSuccess: (_, { message }) =>
      Promise.all([
        queryClient.invalidateQueries({ queryKey: chatKeys.message(message.id) }),
        queryClient.invalidateQueries({ queryKey: chatKeys.messages(message.channelId) }),
      ]),
  });
}
