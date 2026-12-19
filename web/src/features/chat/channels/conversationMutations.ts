// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Starting, joining and opening conversations.
import { useMutation, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { type Channel, chatKeys } from '..';

/** Creates, joins or opens a conversation; the lists refetch. */
function useConversationMutation<T>(run: (input: T) => Promise<Channel>) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: run,
    onSuccess: (channel) =>
      Promise.all([
        queryClient.invalidateQueries({ queryKey: chatKeys.channel(channel.id) }),
        queryClient.invalidateQueries({ queryKey: chatKeys.mine }),
        queryClient.invalidateQueries({ queryKey: chatKeys.directory }),
      ]),
  });
}

export function useCreateChannel() {
  return useConversationMutation(async (body: components['schemas']['ChannelRequest']) => {
    const { data, error, response } = await api.POST('/channels', { body });
    if (error) fail(error, response);
    return data;
  });
}

export function useJoinChannel() {
  return useConversationMutation(async (channelId: string) => {
    const { data, error, response } = await api.POST('/channels/{channelId}/join', {
      params: { path: { channelId } },
    });
    if (error) fail(error, response);
    return data;
  });
}

export function useOpenDirect() {
  return useConversationMutation(async (userIds: string[]) => {
    const { data, error, response } = await api.POST('/direct-channels', { body: { userIds } });
    if (error) fail(error, response);
    return data;
  });
}
