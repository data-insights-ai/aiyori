// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useQuery } from '@tanstack/react-query';

import { api } from '../../api/client';
import { fail } from '../../api/problem';
import type { components } from '../../api/schema.gen';
import type { Channel } from '../chat';
import { useIsGuest } from '../identity';
import { integrationKeys, useRefetchingMutation } from '../integrations';

// Under the integrations' keys, so a resync after a reconnect refetches it
// with those; share.changed (realtime.ts) makes it stale.
export const shareKey = (channelId: string) =>
  [...integrationKeys.all, 'share', channelId] as const;

export type ChannelShare = components['schemas']['ChannelShare'];
type Acceptance = components['schemas']['ChannelShareAcceptance'];

/** Whether a channel may be shared: not a direct conversation, not end-to-end
 * encrypted (the API decides either way). */
export function sharable(channel: Channel): boolean {
  return channel.kind !== 'direct' && !channel.encrypted;
}

/** The share of a channel that may have one with another workspace; null
 * when it has none. Other channels do not ask. share.changed refetches it. */
export function useChannelShare(channel: Channel) {
  const guest = useIsGuest();
  const channelId = channel.id;
  return useQuery({
    queryKey: shareKey(channelId),
    enabled: !guest && sharable(channel),
    queryFn: async (): Promise<ChannelShare | null> => {
      const { data, error, response } = await api.GET('/channels/{channelId}/share', {
        params: { path: { channelId } },
      });
      if (error) fail(error, response);
      return data.share ?? null;
    },
  });
}

/** A change to the channel's share; it refetches. */
function useShareMutation<T, R>(channelId: string, run: (input: T) => Promise<R>) {
  return useRefetchingMutation(shareKey(channelId), run);
}

/** Invites another workspace; the answer holds the code, shown once. */
export function useCreateShare(channelId: string) {
  return useShareMutation(channelId, async () => {
    const { data, error, response } = await api.POST('/channels/{channelId}/share', {
      params: { path: { channelId } },
    });
    if (error) fail(error, response);
    return data;
  });
}

/** Connects the channel to another workspace's invitation. */
export function useAcceptShare(channelId: string) {
  return useShareMutation(channelId, async (body: Acceptance) => {
    const { data, error, response } = await api.POST('/channels/{channelId}/share/accept', {
      params: { path: { channelId } },
      body,
    });
    if (error) fail(error, response);
    return data;
  });
}

/** Stops sharing, or withdraws the invitation. */
export function useDeleteShare(channelId: string) {
  return useShareMutation(channelId, async () => {
    const { error, response } = await api.DELETE('/channels/{channelId}/share', {
      params: { path: { channelId } },
    });
    if (error) fail(error, response);
  });
}
