// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../../../api/client';
import { fail } from '../../../../../api/problem';
import type { components } from '../../../../../api/schema.gen';
import { chatKeys } from '../../..';

export type Poster = components['schemas']['ChannelPoster'];

/** Who posts in a channel besides its owners and admins, once it is an
 * announcement channel (listChannelPosters). */
export function usePosters(channelId: string) {
  return useQuery({
    queryKey: chatKeys.posters(channelId),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/channels/{channelId}/posters', {
        params: { path: { channelId } },
      });
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** Replaces the poster list (setChannelPosters); the list and the channel,
 * whose mayPost it may change, refetch. */
export function useSetPosters(channelId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (items: Poster[]) => {
      const { data, error, response } = await api.PUT('/channels/{channelId}/posters', {
        params: { path: { channelId } },
        body: { items },
      });
      if (error) fail(error, response);
      return data.items;
    },
    onSuccess: () =>
      Promise.all([
        queryClient.invalidateQueries({ queryKey: chatKeys.posters(channelId) }),
        queryClient.invalidateQueries({ queryKey: chatKeys.channel(channelId) }),
      ]),
  });
}
