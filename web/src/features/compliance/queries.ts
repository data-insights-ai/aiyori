// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../api/client';
import { fail } from '../../api/problem';
import type { components } from '../../api/schema.gen';
import { freshly, identityKeys, useSignedOut } from '../identity';

export type RetentionPolicy = components['schemas']['RetentionPolicy'];
export type RetentionChange = components['schemas']['RetentionPolicyChange'];

/** The retention queries, named for realtime events (the feature's realtime.ts). */
export const complianceKeys = {
  all: ['compliance'] as const,
  policy: ['compliance', 'policy'] as const,
  channel: (channelId: string) => ['compliance', 'channel', channelId] as const,
};

/** How long the workspace keeps messages, notifications, runs and audit
 * entries; for everyone signed in. */
export function useRetentionPolicy() {
  return useQuery({
    queryKey: complianceKeys.policy,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/retention');
      if (error) fail(error, response);
      return data;
    },
  });
}

export function useSetRetentionPolicy() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: RetentionChange) => {
      const { data, error, response } = await api.PUT('/retention', { body });
      if (error) fail(error, response);
      return data;
    },
    // A channel's effective period follows the workspace's.
    onSuccess: () => queryClient.invalidateQueries({ queryKey: complianceKeys.all }),
  });
}

export function useChannelRetention(channelId: string) {
  return useQuery({
    queryKey: complianceKeys.channel(channelId),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/channels/{channelId}/retention', {
        params: { path: { channelId } },
      });
      if (error) fail(error, response);
      return data;
    },
  });
}

export function useSetChannelRetention(channelId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (messageDays: number) => {
      const { data, error, response } = await api.PUT('/channels/{channelId}/retention', {
        params: { path: { channelId } },
        body: { messageDays },
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: (data) => {
      queryClient.setQueryData(complianceKeys.channel(channelId), data);
    },
  });
}

/** Deletes the caller's own account; then nobody is signed in, and the
 * page shows sign-in and forgets the account (useSignedOut). */
export function useDeleteMyAccount() {
  const signedOut = useSignedOut();
  return useMutation({
    mutationFn: async () => {
      const { error, response } = await freshly(() => api.DELETE('/me'));
      if (error) fail(error, response);
    },
    onSuccess: signedOut,
  });
}

export function useDeleteUser() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (userId: string) => {
      const { error, response } = await api.DELETE('/users/{userId}', {
        params: { path: { userId } },
      });
      if (error) fail(error, response);
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: identityKeys.all }),
  });
}

/** The export's address: the browser downloads it with the session cookie. */
export const exportUrl = '/api/v1/me/export';
