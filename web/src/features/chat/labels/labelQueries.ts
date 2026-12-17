// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import type { components } from '../../../api/schema.gen';
import { fail } from '../../../api/problem';

export type Label = components['schemas']['Label'];

/** The labels and each channel's: a channel's key starts with the set's,
 * so a renamed or deleted label refetches every channel's list too. */
export const labelKeys = {
  all: ['chat', 'labels'] as const,
  channel: (channelId: string) => ['chat', 'labels', 'channel', channelId] as const,
};

/** The workspace's labels, by name. */
export function useLabels() {
  return useQuery({
    queryKey: labelKeys.all,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/labels');
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** A channel's labels, by name; asked only when enabled (a direct
 * conversation has none). */
export function useChannelLabels(channelId: string, enabled = true) {
  return useQuery({
    queryKey: labelKeys.channel(channelId),
    enabled,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/channels/{channelId}/labels', {
        params: { path: { channelId } },
      });
      if (error) fail(error, response);
      return data.items;
    },
  });
}

function useRefetchLabels() {
  const queryClient = useQueryClient();
  return () => queryClient.invalidateQueries({ queryKey: labelKeys.all });
}

/** Creates a label, or renames the one with `id`; admins. */
export function useSaveLabel() {
  const refetch = useRefetchLabels();
  return useMutation({
    mutationFn: async ({ id, name }: { id?: string; name: string }) => {
      const { data, error, response } = id
        ? await api.PATCH('/labels/{labelId}', {
            params: { path: { labelId: id } },
            body: { name },
          })
        : await api.POST('/labels', { body: { name } });
      if (error) fail(error, response);
      return data;
    },
    onSettled: refetch,
  });
}

/** Deletes a label, which comes off every channel; admins. */
export function useDeleteLabel() {
  const refetch = useRefetchLabels();
  return useMutation({
    mutationFn: async (labelId: string) => {
      const { error, response } = await api.DELETE('/labels/{labelId}', {
        params: { path: { labelId } },
      });
      if (error) fail(error, response);
    },
    onSettled: refetch,
  });
}

/** Puts a label on the channel (on) or takes it off; its owners and admins. */
export function useChannelLabel(channelId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ labelId, on }: { labelId: string; on: boolean }) => {
      const options = { params: { path: { channelId, labelId } } };
      const { error, response } = on
        ? await api.PUT('/channels/{channelId}/labels/{labelId}', options)
        : await api.DELETE('/channels/{channelId}/labels/{labelId}', options);
      if (error) fail(error, response);
    },
    onSettled: () => queryClient.invalidateQueries({ queryKey: labelKeys.channel(channelId) }),
  });
}
