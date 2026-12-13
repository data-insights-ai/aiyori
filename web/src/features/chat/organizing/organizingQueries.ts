// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import { chatKeys, type Message, savedKeys } from '..';

/** A channel's pinned messages, last pinned first. */
export function usePins(channelId: string) {
  return useQuery({
    queryKey: chatKeys.pins(channelId),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/channels/{channelId}/pins', {
        params: { path: { channelId } },
      });
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** Pins (`pinned` true) or unpins a message; the channel's pins refetch. */
export function useSetPinned(channelId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ messageId, pinned }: { messageId: string; pinned: boolean }) => {
      const params = { params: { path: { messageId } } };
      const { error, response } = pinned
        ? await api.PUT('/messages/{messageId}/pin', params)
        : await api.DELETE('/messages/{messageId}/pin', params);
      if (error) fail(error, response);
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: chatKeys.pins(channelId) }),
  });
}

/** The caller's newest saves: one page of 200, which is what the list and
 * the save buttons show. */
export function useSaved() {
  return useQuery({
    queryKey: chatKeys.saved,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/saved-messages', {
        params: { query: { limit: 200 } },
      });
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** Saves (`saved` true) or forgets a message; the saved list refetches. */
export function useSetSaved() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ message, saved }: { message: Message; saved: boolean }) => {
      const params = { params: { path: { messageId: message.id } } };
      const { error, response } = saved
        ? await api.PUT('/saved-messages/{messageId}', params)
        : await api.DELETE('/saved-messages/{messageId}', params);
      if (error) fail(error, response);
    },
    onSuccess: (_, { message }) =>
      Promise.all(
        savedKeys(message.channelId, message.id).map((queryKey) =>
          queryClient.invalidateQueries({ queryKey }),
        ),
      ),
  });
}
