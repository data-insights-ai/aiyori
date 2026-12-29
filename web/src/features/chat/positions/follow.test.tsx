// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { act, renderHook, waitFor } from '@testing-library/react';
import { HttpResponse, http as mswHttp } from 'msw';
import type { ReactNode } from 'react';

import { retryWait, tryNow } from '../../../api/keepTrying';
import { createQueryClient } from '../../../app/queryClient';
import { server } from '../../../mocks/server';
import { forgetAccount } from '../../identity';
import { resetIdentityMock } from '../../identity/mocks/identity';
import { state } from '../mocks/chatState';
import { mockMessageFromBob } from '../mocks/fromBob';
import { chatKeys, useMyChannels } from '../queries';
import { followPositions } from './following';

/** Fails the next `times` reads of single entries of the list. */
function failing(times: number) {
  let left = times;
  server.use(
    mswHttp.get('/api/v1/channels', ({ request }) =>
      new URL(request.url).searchParams.has('id') && left-- > 0
        ? HttpResponse.json(
            { type: 'about:blank', title: 'restarting', status: 503 },
            { status: 503 },
          )
        : undefined,
    ),
  );
}

// The sync says once what moved: an entry that could not be read then is
// read again, by itself and at once when the connection is back.
test.each([
  ['by itself', 0],
  ['once the connection is back', 60_000],
])('an entry whose read failed is read again %s', async (_, wait) => {
  resetIdentityMock(true);
  retryWait.ms = wait;
  onTestFinished(() => {
    retryWait.ms = 2000;
  });
  const client = createQueryClient();
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
  const direct = state.channels.find((c) => c.kind === 'direct');
  if (!direct) throw new Error('no direct conversation');
  const list = renderHook(() => useMyChannels(), { wrapper });
  const unread = () => list.result.current.data?.find((c) => c.id === direct.id)?.unreadCount ?? 0;
  await waitFor(() => {
    expect(list.result.current.isSuccess).toBe(true);
  });
  await act(() => followPositions(client));
  const before = unread();
  mockMessageFromBob(direct.id, 'one more');
  failing(1);
  let followed = false;
  const following = followPositions(client).then(() => {
    followed = true;
  });
  if (wait > 0) {
    await waitFor(() => {
      tryNow();
      expect(followed).toBe(true);
    });
  }
  await act(() => following);
  await waitFor(() => {
    expect(unread()).toBe(before + 1);
  });
});

// A large conversation's event tells only its latest state: a message right
// after a rename hides the rename there, so the sync says it to what shows
// the name elsewhere; a message alone leaves that as it is.
test('a rename hidden by the next message still reaches the channel browser', async () => {
  resetIdentityMock(true);
  const client = createQueryClient();
  const channel = state.channels.find((c) => c.kind === 'public');
  if (!channel) throw new Error('no channel');
  const head = {
    channelId: channel.id,
    seq: 5,
    lastMsgSeq: 5,
    lastBroadcastSeq: 0,
    lastMetaSeq: 1,
    readSeq: 5,
  };
  client.setQueryData(chatKeys.mine, [{ ...channel, unread: true, head }]);
  client.setQueryData(chatKeys.directory, []);
  const sync = async (moved: Partial<typeof head>) => {
    server.use(
      mswHttp.get('/api/v1/sync', () =>
        HttpResponse.json({
          cursor: 'c',
          reset: false,
          channels: [{ ...head, ...moved }],
          changes: [],
          threads: [],
        }),
      ),
    );
    await followPositions(client);
    return client.getQueryState(chatKeys.directory)?.isInvalidated;
  };
  expect(await sync({ seq: 6, lastMsgSeq: 6 })).toBe(false);
  expect(await sync({ seq: 8, lastMsgSeq: 8, lastMetaSeq: 7 })).toBe(true);
});

// The entries asked for as one person must not land in the next one's list.
test('an entry still being read as its person signs out stays out of the next list', async () => {
  resetIdentityMock(true);
  const client = createQueryClient();
  client.setQueryData(chatKeys.mine, []);
  let land: () => void = () => undefined;
  const landed = new Promise<void>((resolve) => {
    land = resolve;
  });
  const reading = vi.fn();
  server.use(
    mswHttp.get('/api/v1/channels', async () => {
      reading();
      await landed;
      return undefined;
    }),
  );
  const direct = state.channels.find((c) => c.kind === 'direct')?.id ?? '';
  const following = followPositions(client, { channel: direct, thread: '' }).catch(() => undefined);
  await waitFor(() => {
    expect(reading).toHaveBeenCalled();
  });
  await forgetAccount(client);
  client.setQueryData(chatKeys.mine, []);
  land();
  await following;
  expect(client.getQueryData(chatKeys.mine)).toEqual([]);
});
