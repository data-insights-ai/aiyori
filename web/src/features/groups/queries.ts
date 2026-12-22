// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useMemo } from 'react';

import { api } from '../../api/client';
import { fail } from '../../api/problem';
import type { components } from '../../api/schema.gen';
import { useIsGuest } from '../identity';
import type { GroupList } from '../slots';

export type Group = components['schemas']['Group'];
type GroupRequest = components['schemas']['GroupRequest'];
type GroupChange = components['schemas']['GroupChange'];

// The event group.updated (the feature's realtime.ts) invalidates these.
export const groupKeys = {
  all: ['groups'] as const,
};

/** Every group with its members, for everyone signed in (docs/explanation/user-groups.md) but a
 * guest, to whom groups are closed (docs/explanation/guests.md). */
export function useGroups() {
  const guest = useIsGuest();
  return useQuery({
    queryKey: groupKeys.all,
    enabled: !guest,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/groups');
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** The groups as chat and notify mention, name and pick them (slot
 * groups). */
export const groupDirectory: GroupList = function useGroupDirectory() {
  const data = useGroups().data;
  return useMemo(
    () =>
      data?.map((g) => ({
        id: g.id,
        handle: g.handle,
        displayName: g.displayName,
        memberIds: g.memberIds,
        handManagedBy: g.managed || g.claim ? undefined : g.createdBy,
      })),
    [data],
  );
};

/** Whether the caller may change a group: its creator and admins. */
export function mayManage(group: Group, me: { id: string; role: string }): boolean {
  // A group an identity provider manages changes only through it.
  return !group.managed && (me.role === 'admin' || group.createdBy === me.id);
}

function useRefresh() {
  const queryClient = useQueryClient();
  return () => queryClient.invalidateQueries({ queryKey: groupKeys.all });
}

export function useCreateGroup() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (body: GroupRequest) => {
      const { data, error, response } = await api.POST('/groups', { body });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: refresh,
  });
}

export function useUpdateGroup(groupId: string) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (body: GroupChange) => {
      const { data, error, response } = await api.PATCH('/groups/{groupId}', {
        params: { path: { groupId } },
        body,
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: refresh,
  });
}

export function useDeleteGroup(groupId: string) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async () => {
      const { error, response } = await api.DELETE('/groups/{groupId}', {
        params: { path: { groupId } },
      });
      if (error) fail(error, response);
    },
    onSuccess: refresh,
  });
}

/** Adds (`add`) or removes someone; removing oneself leaves the group. */
export function useGroupMember(groupId: string) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async ({ userId, add }: { userId: string; add: boolean }) => {
      const params = { path: { groupId, userId } };
      const { error, response } = add
        ? await api.PUT('/groups/{groupId}/members/{userId}', { params })
        : await api.DELETE('/groups/{groupId}/members/{userId}', { params });
      if (error) fail(error, response);
    },
    onSuccess: refresh,
  });
}

/** Has a sign-on provider's group claim manage the group, or clears it
 * (undefined), as an admin. */
export function useGroupClaim(groupId: string) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (body: { providerId: string; claim: string } | undefined) => {
      const params = { path: { groupId } };
      const { error, response } = body
        ? await api.PUT('/groups/{groupId}/claim', { params, body })
        : await api.DELETE('/groups/{groupId}/claim', { params });
      if (error) fail(error, response);
    },
    onSuccess: refresh,
  });
}
