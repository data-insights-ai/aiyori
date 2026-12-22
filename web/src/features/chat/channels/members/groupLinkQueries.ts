// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../../api/client';
import { fail } from '../../../../api/problem';
import { chatKeys } from '../..';

/** A channel's linked groups (docs/explanation/user-groups.md): their members join it and leave
 * it with the group. */
export const groupLinksKey = (channelId: string) => ['chat', 'group-links', channelId] as const;

export function useChannelGroups(channelId: string) {
  return useQuery({
    queryKey: groupLinksKey(channelId),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/channels/{channelId}/groups', {
        params: { path: { channelId } },
      });
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** Refetches the links and the members, which a link changes. */
function useLinksChanged(channelId: string) {
  const queryClient = useQueryClient();
  return () =>
    Promise.all([
      queryClient.invalidateQueries({ queryKey: groupLinksKey(channelId) }),
      queryClient.invalidateQueries({ queryKey: chatKeys.members(channelId) }),
    ]);
}

/** Links a group, or changes whether it is a default link (admins). */
export function useLinkGroup(channelId: string) {
  const changed = useLinksChanged(channelId);
  return useMutation({
    mutationFn: async ({ groupId, isDefault }: { groupId: string; isDefault: boolean }) => {
      const { data, error, response } = await api.PUT('/channels/{channelId}/groups/{groupId}', {
        params: { path: { channelId, groupId } },
        body: { default: isDefault },
      });
      if (error) fail(error, response);
      return data;
    },
    onSettled: changed,
  });
}

/** Unlinks a group: those who came only through it leave. */
export function useUnlinkGroup(channelId: string) {
  const changed = useLinksChanged(channelId);
  return useMutation({
    mutationFn: async (groupId: string) => {
      const { error, response } = await api.DELETE('/channels/{channelId}/groups/{groupId}', {
        params: { path: { channelId, groupId } },
      });
      if (error) fail(error, response);
    },
    onSettled: changed,
  });
}
