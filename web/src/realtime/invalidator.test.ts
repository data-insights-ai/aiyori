// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClient, QueryObserver, type QueryKey } from '@tanstack/react-query';

import { billingKeys } from '../features/assistant/queries';
import { positionsOf } from '../features/chat/positions';
import { chatKeys, newestChannelOf } from '../features/chat/queries';
import { keysFor } from './events';
import { holdingKey } from './holding';
import { createInvalidator, invalidatorOf } from './invalidator';

afterEach(() => {
  vi.useRealTimers();
});

/** An invalidator with fake timers and a costly window of a second, and
 * the keys it refetched. */
function recorded() {
  vi.useFakeTimers();
  const refetched: QueryKey[] = [];
  const stale = createInvalidator(
    (key) => refetched.push(key),
    () => 1000,
  );
  return { refetched, stale };
}

test('a burst of events refetches the conversation list and the AI usage once, the rest once per task', async () => {
  const { refetched, stale } = recorded();

  // Fifty messages in ten channels, each heard by the sidebar and the page,
  // each an assistant's answer whose run adds to the usage.
  for (let i = 0; i < 50; i++) {
    const keys = [chatKeys.messages(`c${String(i % 10)}`), chatKeys.mine, billingKeys.allUsage];
    stale(keys);
    stale(keys);
  }
  await Promise.resolve();
  expect(refetched).toHaveLength(10);
  expect(refetched).not.toContainEqual(chatKeys.mine);

  vi.advanceTimersByTime(999);
  expect(refetched).not.toContainEqual(chatKeys.mine);
  vi.advanceTimersByTime(1);
  expect(refetched.filter((k) => k === chatKeys.mine)).toHaveLength(1);
  expect(refetched.filter((k) => k === billingKeys.allUsage)).toHaveLength(1);

  // The next event opens a new window.
  stale([chatKeys.mine]);
  vi.advanceTimersByTime(1000);
  expect(refetched.filter((k) => k === chatKeys.mine)).toHaveLength(2);
});

test('the resyncs of many topics after a reconnect refetch each family once', async () => {
  const { refetched, stale } = recorded();

  // Each of forty conversations confirms its subscription in a task of its own.
  for (let i = 0; i < 40; i++) {
    stale([['chat'], ['notify']], true);
    await Promise.resolve();
  }
  vi.advanceTimersByTime(1000);
  expect(refetched).toEqual([['chat'], ['notify']]);
});

// A renamed person refetches only the lists that show them: a search of
// people without them is no news to the page (holdingKey).
test('a change of one person refetches only the lists that show them', async () => {
  const queryClient = new QueryClient();
  const shown = ['identity', 'users', 'ada'];
  const other = ['identity', 'users', 'zoe'];
  queryClient.setQueryData(shown, [{ id: 'u1', displayName: 'Ada' }]);
  queryClient.setQueryData(other, [{ id: 'u2', displayName: 'Zoe' }]);
  invalidatorOf(queryClient)([holdingKey(['identity', 'users'], 'u1')]);
  await vi.waitFor(() => {
    expect(queryClient.getQueryState(shown)?.isInvalidated).toBe(true);
  });
  expect(queryClient.getQueryState(other)?.isInvalidated).toBe(false);
});

// The load bar of ADR 0032: twenty members posting six messages a second
// in a small channel. Each member hears channel.advanced on their own
// topic for every message, and one who looks at the channel hears
// message.posted on its topic too: 360 events each a minute, each heard by
// the sidebar and the page. Following the positions is one sync a window,
// whose heads patch the channel's entry without a read of it
// (following.test.ts), and the page on screen reads its newest messages
// at most twice a second: far below the 600 requests a minute a person
// may make.
test('a busy conversation costs a member a bounded number of requests a minute', async () => {
  vi.useFakeTimers();
  const refetched: QueryKey[] = [];
  const stale = createInvalidator(
    (key) => refetched.push(key),
    () => 1000,
    () => 500,
  );
  for (let i = 0; i < 6 * 60; i++) {
    const seq = 10 + i;
    // The sidebar and the page both listen.
    for (let listener = 0; listener < 2; listener++) {
      stale(
        keysFor({
          type: 'channel.advanced',
          channelId: 'c1',
          seq,
          lastMsgSeq: seq,
          lastMetaSeq: 3,
        }),
      );
      stale(
        keysFor({
          type: 'message.posted',
          channelId: 'c1',
          messageId: `m${String(i)}`,
          userId: 'u2',
        }),
      );
    }
    await vi.advanceTimersByTimeAsync(1000 / 6);
  }
  await vi.advanceTimersByTimeAsync(1000);
  const syncs = refetched.filter((k) => positionsOf(k) !== undefined).length;
  const newest = refetched.filter((k) => newestChannelOf(k) !== undefined).length;
  // Anything else is a query that reads only while it is shown: the
  // conversation's files panel, a message by id.
  const rest = refetched.filter(
    (k) => positionsOf(k) === undefined && newestChannelOf(k) === undefined,
  );
  expect(syncs).toBeLessThanOrEqual(61);
  expect(newest).toBeLessThanOrEqual(121);
  expect(syncs + newest).toBeLessThan(200);
  expect(rest.every((k) => k[1] === 'files' || k[1] === 'message')).toBe(true);
});

// An event while a query loads for the first time: the load may answer
// from before it, and TanStack joins the refetch to that load, so the
// query reads once more after it (a failed answer on a thread just
// opened stayed "writing").
test('an event during a first load reads the query again after it', async () => {
  const queryClient = new QueryClient();
  const key = chatKeys.replies('root');
  const answers: ((v: string) => void)[] = [];
  const observer = new QueryObserver(queryClient, {
    queryKey: key,
    queryFn: () => new Promise<string>((resolve) => answers.push(resolve)),
  });
  const stop = observer.subscribe(() => undefined);
  await vi.waitFor(() => {
    expect(answers).toHaveLength(1);
  });
  invalidatorOf(queryClient)([key]);
  answers[0]?.('writing');
  await vi.waitFor(() => {
    expect(answers).toHaveLength(2);
  });
  answers[1]?.('failed');
  await vi.waitFor(() => {
    expect(queryClient.getQueryData(key)).toBe('failed');
  });
  stop();
});
