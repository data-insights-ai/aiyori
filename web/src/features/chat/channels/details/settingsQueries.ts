// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api, searchPage } from '../../../../api/client';
import { fail } from '../../../../api/problem';
import type { components, operations } from '../../../../api/schema.gen';
import { useSettled } from '../../../../ui/settled';
import { chatKeys } from '../..';

export type ChannelChange = components['schemas']['ChannelChange'];
export type FileKind = components['schemas']['ChannelFileKind'];

/** Changes a channel (`updateChannel`); the channel and the lists that
 * show it refetch. */
export function useUpdateChannel(channelId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: ChannelChange) => {
      const { data, error, response } = await api.PATCH('/channels/{channelId}', {
        params: { path: { channelId } },
        body,
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: () =>
      Promise.all([
        queryClient.invalidateQueries({ queryKey: chatKeys.channel(channelId) }),
        queryClient.invalidateQueries({ queryKey: chatKeys.mine }),
        queryClient.invalidateQueries({ queryKey: chatKeys.directory }),
      ]),
  });
}

/** How many files a channel has, to the first 200: the header's count,
 * "200+" beyond. Under the files' key, so it goes stale with them. */
export function useFileCount(channelId: string) {
  return useQuery({
    queryKey: [...chatKeys.files(channelId), 'count'],
    queryFn: async () => {
      const { data, error, response } = await api.GET('/channels/{channelId}/files', {
        params: { path: { channelId }, query: { limit: 200 } },
      });
      if (error) fail(error, response);
      return { count: data.items.length, more: data.nextCursor !== undefined };
    },
  });
}

/** An order of a channel's files, as listChannelFiles takes it. */
export type FileSort = NonNullable<
  NonNullable<operations['listChannelFiles']['parameters']['query']>['sort']
>;

/** A channel's files of one kind or all, whose name holds `text`, in
 * `sort`'s order, a page at a time as the list scrolls; the channel's
 * message events make them stale. */
export function useChannelFiles(
  channelId: string,
  { kind, text, sort }: { kind: FileKind | ''; text: string; sort: FileSort },
) {
  const q = useSettled(text.trim());
  return useInfiniteQuery({
    queryKey: [...chatKeys.files(channelId), kind, q, sort],
    initialPageParam: undefined as string | undefined,
    queryFn: async ({ pageParam }) => {
      const { data, error, response } = await api.GET('/channels/{channelId}/files', {
        params: {
          path: { channelId },
          query: {
            sort,
            ...searchPage(q, pageParam),
            ...(kind === '' ? {} : { type: kind }),
          },
        },
      });
      if (error) fail(error, response);
      return data;
    },
    getNextPageParam: (page) => page.nextCursor,
  });
}
