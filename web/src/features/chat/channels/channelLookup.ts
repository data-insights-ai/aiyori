// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useQueryClient } from '@tanstack/react-query';
import { useEffect, useReducer } from 'react';

import { batched } from '../../../api/batch';
import { api } from '../../../api/client';
import { fail } from '../../../api/problem';

import { useChannelDirectory } from './channelDirectory';
import { type Channel, chatKeys, useMyChannels } from '..';

/** The most characters a channel search sends (listChannelDirectory's q). */
export const maxChannelSearch = 80;

/** The channels of a task's ids, read in one request (getChannels). */
const load = batched<Channel>(async (ids) => {
  const { data, error, response } = await api.GET('/channels/by-id', {
    params: { query: { id: ids } },
  });
  if (error) fail(error, response);
  return new Map(data.items.map((c) => [c.id, c]));
});

// Under the channel's key, so what makes it stale makes this stale too;
// apart from getChannel's own, which holds more.
const namedKey = (id: string) => [...chatKeys.channel(id), 'named'] as const;
const namedQuery = (id: string) => ({
  queryKey: namedKey(id),
  queryFn: () => load(id),
  retry: false,
});

// What the server takes as a channel id; anything else names none.
const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

/** Channel id to the channel: one's own conversations as listed, any
 * other read by id once it is asked for, the ids a render asks for in one
 * request after it, so a picker or a list names what it holds without
 * listing every channel. Undefined while it loads and for one the caller
 * cannot read. */
export function useChannelLookup(): (id: string) => Channel | undefined {
  const client = useQueryClient();
  const mine = useMyChannels().data;
  // A channel read by id arriving renders the names again.
  const [, arrived] = useReducer((n: number) => n + 1, 0);
  useEffect(
    () =>
      client.getQueryCache().subscribe((event) => {
        const [scope, kind] = event.query.queryKey as readonly unknown[];
        if (event.type === 'updated' && scope === 'chat' && kind === 'channel') arrived();
      }),
    [client],
  );
  const known = new Map((mine ?? []).map((c) => [c.id, c]));
  return (id) => {
    const c = known.get(id) ?? client.getQueryData<Channel | null>(namedKey(id)) ?? undefined;
    if (!c && mine && uuid.test(id) && !client.getQueryState(namedKey(id)))
      // After this render, so the request names every id it reads.
      queueMicrotask(() => {
        if (!client.getQueryState(namedKey(id)))
          client.query(namedQuery(id)).catch(() => undefined);
      });
    return c;
  };
}

/** The channels whose name (or `title`) holds `text`: one's own conversations (with
 * readableBy those that account reads too), then with `publicToo` the
 * public channels the server finds for it, a page of them. */
export function useChannelSearch(
  text: string,
  {
    readableBy,
    publicToo,
    title = (c) => c.name ?? '',
  }: { readableBy?: string | undefined; publicToo: boolean; title?: (c: Channel) => string },
): Channel[] {
  const typed = text.trim().replace(/^#/, '').toLowerCase();
  const mine = useMyChannels(readableBy).data ?? [];
  const found = useChannelDirectory(typed, 'name', publicToo, { type: 'public' }).items;
  const channels = new Map<string, Channel>();
  for (const c of mine)
    if (typed === '' || title(c).toLowerCase().includes(typed)) channels.set(c.id, c);
  if (publicToo) for (const c of found) if (!channels.has(c.id)) channels.set(c.id, c);
  return [...channels.values()];
}
