// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClient, QueryObserver, focusManager, onlineManager } from '@tanstack/react-query';

import { ProblemError, Unreachable } from '../api/problem';
import {
  connectionLost,
  connectionUp,
  downAfter,
  keepQueriesCurrent,
  outageMark,
  outageSince,
  realtimeDown,
  resetRealtimeStatus,
} from './status';

beforeEach(() => {
  vi.useFakeTimers();
});
afterEach(() => {
  resetRealtimeStatus();
  vi.useRealTimers();
  focusManager.setFocused(undefined);
});

// A Wi-Fi switch, a VPN or a restart of the server is over within seconds:
// the client reconnects and recovers what it missed, and the page says
// nothing of it, however many attempts failed meanwhile.
test('a connection lost briefly is not counted as down', () => {
  const before = outageMark();
  connectionLost();
  vi.advanceTimersByTime(downAfter.ms - 1);
  connectionLost();
  connectionLost();
  connectionLost();
  expect(realtimeDown.get()).toBe(false);
  connectionUp();
  vi.advanceTimersByTime(downAfter.ms);
  expect(realtimeDown.get()).toBe(false);
  expect(outageSince(before)).toBe(false);
});

test('a connection lost for longer is down until it comes back', () => {
  connectionLost();
  vi.advanceTimersByTime(downAfter.ms);
  expect(realtimeDown.get()).toBe(true);
  connectionUp();
  expect(realtimeDown.get()).toBe(false);
  // The clock starts again with the next loss.
  connectionLost();
  vi.advanceTimersByTime(downAfter.ms - 1);
  expect(realtimeDown.get()).toBe(false);
});

test('while realtime is down a return to the tab refetches; its return leaves that to each topic', () => {
  const queryClient = new QueryClient();
  const invalidate = vi.spyOn(queryClient, 'invalidateQueries');
  const stop = keepQueriesCurrent(queryClient);
  const before = outageMark();
  connectionLost();
  focusManager.setFocused(true);
  expect(invalidate).not.toHaveBeenCalled();

  vi.advanceTimersByTime(downAfter.ms);
  expect(realtimeDown.get()).toBe(true);
  focusManager.setFocused(false);
  focusManager.setFocused(true);
  expect(invalidate).toHaveBeenCalledTimes(1);
  const during = outageMark();

  connectionUp();
  expect(realtimeDown.get()).toBe(false);
  expect(invalidate).toHaveBeenCalledTimes(1);
  // A topic asked for before or during the outage refetches once subscribed.
  expect(outageSince(before)).toBe(true);
  expect(outageSince(during)).toBe(true);
  expect(outageSince(outageMark())).toBe(false);
  stop();
});

// A read that failed while the network or the server was away would say
// so until the person reloads: no event refetches it, as the topics
// recover their events from the server's history. The connection coming
// up, or the browser coming back online, shows the server may be
// reachable again, so such reads run again; one the server refused does
// not. Its ErrorText goes with its error.
async function failedReads(queryClient: QueryClient) {
  const reads = new Map<string, number>();
  const stops: (() => void)[] = [];
  // Read on a page: a query some component shows.
  const failOnce = async (key: string, error: Error) => {
    const read = () => {
      reads.set(key, (reads.get(key) ?? 0) + 1);
      return reads.get(key) === 1 ? Promise.reject(error) : Promise.resolve(key);
    };
    const shown = new QueryObserver(queryClient, { queryKey: [key], queryFn: read });
    stops.push(shown.subscribe(() => undefined));
    await vi.waitFor(() => {
      expect(shown.getCurrentResult().error).toBe(error);
    });
  };
  await failOnce('away', new Unreachable(new TypeError('Failed to fetch')));
  await failOnce('unanswered', new DOMException('too slow', 'TimeoutError'));
  await failOnce('refused', new ProblemError(403, 'Forbidden'));
  return {
    reads,
    stop: () => {
      for (const stop of stops) stop();
    },
  };
}

test.each([
  [
    'the connection comes up',
    () => {
      connectionUp();
    },
  ],
  [
    'the browser comes back online',
    () => {
      onlineManager.setOnline(false);
      onlineManager.setOnline(true);
    },
  ],
])('when %s, reads that failed for want of a connection run again', async (_, back) => {
  vi.useRealTimers();
  // Without TanStack's own refetch on online, which would hide whether
  // keepQueriesCurrent does it, and refetches refusals too.
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, refetchOnReconnect: false } },
  });
  const stop = keepQueriesCurrent(queryClient);
  const shown = await failedReads(queryClient);

  back();
  await vi.waitFor(() => {
    expect(queryClient.getQueryData(['away'])).toBe('away');
  });
  await vi.waitFor(() => {
    expect(queryClient.getQueryData(['unanswered'])).toBe('unanswered');
  });
  expect(queryClient.getQueryState(['away'])?.error).toBeNull();
  expect(shown.reads.get('refused')).toBe(1);
  shown.stop();
  stop();
});

// The network that dropped the connection may have taken along the answer
// of a read that waits, and its event is not told twice.
test.each([
  ['a read still waiting', 2],
  ['a first load still waiting', 1],
])('when the connection comes back, %s is asked again', async (_, hangs) => {
  vi.useRealTimers();
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const stop = keepQueriesCurrent(queryClient);
  connectionUp();
  let asked = 0;
  const shown = new QueryObserver(queryClient, {
    queryKey: ['page'],
    queryFn: () =>
      ++asked === hangs ? new Promise<string>(() => undefined) : `answer ${String(asked)}`,
  });
  const leave = shown.subscribe(() => undefined);
  if (hangs === 2) {
    await vi.waitFor(() => {
      expect(shown.getCurrentResult().data).toBe('answer 1');
    });
    void queryClient.invalidateQueries({ queryKey: ['page'] });
  }
  expect(asked).toBe(hangs);

  connectionUp();
  await vi.waitFor(() => {
    expect(shown.getCurrentResult().data).toBe(`answer ${String(hangs + 1)}`);
  });
  leave();
  stop();
});
