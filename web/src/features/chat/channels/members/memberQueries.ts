// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../../api/client';
import { fail } from '../../../../api/problem';
import { chatKeys } from '../..';

/** Refetches what a change of a channel's members touches. */
function useMembersChanged(channelId: string) {
  const queryClient = useQueryClient();
  return () =>
    Promise.all([
      queryClient.invalidateQueries({ queryKey: chatKeys.members(channelId) }),
      queryClient.invalidateQueries({ queryKey: chatKeys.channel(channelId) }),
      queryClient.invalidateQueries({ queryKey: chatKeys.mine }),
    ]);
}

/** Adds people and groups' members to a channel, one call each, as the
 * API takes them: a group's members join once, and the channel keeps no
 * link to the group (docs/explanation/user-groups.md). Gives how many joined. */
export function useAddMembers(channelId: string) {
  const changed = useMembersChanged(channelId);
  return useMutation({
    mutationFn: async ({ userIds, groupIds }: { userIds: string[]; groupIds: string[] }) => {
      for (const userId of userIds) {
        const { error, response } = await api.POST('/channels/{channelId}/members', {
          params: { path: { channelId } },
          body: { userId },
        });
        if (error) fail(error, response);
      }
      let joined = userIds.length;
      for (const groupId of groupIds) {
        const { data, error, response } = await api.POST('/channels/{channelId}/groups', {
          params: { path: { channelId } },
          body: { groupId },
        });
        if (error) fail(error, response);
        joined += data.items.length;
      }
      return joined;
    },
    onSettled: changed,
  });
}

/** Removes someone from a channel, or the caller themselves: leaving. */
export function useRemoveMember(channelId: string) {
  const changed = useMembersChanged(channelId);
  return useMutation({
    mutationFn: async (userId: string) => {
      const { error, response } = await api.DELETE('/channels/{channelId}/members/{userId}', {
        params: { path: { channelId, userId } },
      });
      if (error) fail(error, response);
    },
    onSuccess: changed,
  });
}
