// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useInfiniteQuery } from '@tanstack/react-query';

import { api, searchPage } from '../../../api/client';
import { useSettled } from '../../../ui/settled';
import { fail } from '../../../api/problem';
import type { operations } from '../../../api/schema.gen';
import { chatKeys } from '..';

type DirectoryParams = NonNullable<operations['listChannelDirectory']['parameters']['query']>;

/** An order of the channel directory, as listChannelDirectory takes it. */
export type DirectorySort = NonNullable<DirectoryParams['sort']>;

/** Which kind of channels the directory lists: open public and private
 * ones, only one kind, or the archived ones. */
export type DirectoryType = NonNullable<DirectoryParams['type']>;

/** Whether the directory lists the channels the caller is in, or not. */
export type DirectoryShow = NonNullable<DirectoryParams['show']>;

const pageSize = 50;

/** The channels to browse (the public ones and the caller's private ones)
 * whose name or topic holds `text`, of `type` and `show` (the open ones by
 * default), in `sort`'s order, a page at a time (none while not
 * `enabled`); under chatKeys.directory, so what makes the list stale makes
 * these stale too. */
export function useChannelDirectory(
  text: string,
  sort: DirectorySort,
  enabled = true,
  filter: { type?: DirectoryType; show?: DirectoryShow } = {},
) {
  const q = useSettled(text.trim());
  const type = filter.type ?? 'all';
  const show = filter.show ?? 'all';
  const query = useInfiniteQuery({
    queryKey: [...chatKeys.directory, 'pages', q, sort, type, show],
    enabled,
    initialPageParam: undefined as string | undefined,
    queryFn: async ({ pageParam }) => {
      const { data, error, response } = await api.GET('/channel-directory', {
        params: { query: { limit: pageSize, sort, type, show, ...searchPage(q, pageParam) } },
      });
      if (error) fail(error, response);
      return data;
    },
    getNextPageParam: (page) => page.nextCursor,
  });
  return { ...query, items: query.data?.pages.flatMap((p) => p.items) ?? [], searched: q };
}
