// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// After a drop the client waits between attempts, longer with each one
// that failed. The person who comes back to the tab, or whose browser comes
// back online, should not wait for the next attempt: the client tries at
// once. Its own online handler does that (centrifuge-js tries at once on
// online while it is connecting), so the source hands it the browser's
// events and an online one when the person returns.
import type { Centrifuge, Options } from 'centrifuge';

import { centrifugeSource } from './centrifuge';
import { downAfter, realtimeDown, resetRealtimeStatus } from './status';

const options: Partial<Options>[] = [];
type Handler = (ctx: { client?: string }) => void;
const handlers = new Map<string, Handler[]>();
class FakeCentrifuge {
  state = 'connecting';
  constructor(_url: string, opts: Partial<Options>) {
    options.push(opts);
  }
  on(event: string, handler: Handler) {
    handlers.set(event, [...(handlers.get(event) ?? []), handler]);
  }
  connect() {
    // The test plays the server.
  }
  getSubscription() {
    return null;
  }
  newSubscription() {
    return { on: () => undefined, subscribe: () => undefined };
  }
}

function connect() {
  options.length = 0;
  handlers.clear();
  centrifugeSource(FakeCentrifuge as unknown as typeof Centrifuge).subscribe(
    'user:ada',
    () => undefined,
  );
  const target = options[0]?.networkEventTarget;
  if (!target) throw new Error('no network events handed to the client');
  const heard: string[] = [];
  for (const type of ['online', 'offline'])
    target.addEventListener(type, () => {
      heard.push(type);
    });
  return heard;
}

afterEach(() => {
  resetRealtimeStatus();
  vi.useRealTimers();
});

test('the client tries at once when the person returns to the tab or the browser goes online', () => {
  const heard = connect();
  window.dispatchEvent(new Event('offline'));
  window.dispatchEvent(new Event('online'));
  document.dispatchEvent(new Event('visibilitychange'));
  window.dispatchEvent(new Event('focus'));
  expect(heard).toEqual(['offline', 'online', 'online', 'online']);
});

test('the wait between attempts stays short enough to come back soon after the server', () => {
  connect();
  expect(options[0]?.maxReconnectDelay).toBeLessThanOrEqual(downAfter.ms / 2);
});

// The clock of the notice starts when the connection is lost, not when
// enough attempts failed: their number depends on the client's waits.
test('a lost connection starts the clock of the notice', () => {
  vi.useFakeTimers();
  connect();
  for (const handler of handlers.get('connecting') ?? []) handler({});
  vi.advanceTimersByTime(downAfter.ms);
  expect(realtimeDown.get()).toBe(true);
  for (const handler of handlers.get('connected') ?? []) handler({ client: 'c' });
  expect(realtimeDown.get()).toBe(false);
});

// A client stopped for good (its token refused: signed out) tries nothing
// more: the page must not say it keeps trying, nor refetch everything on
// every return to the tab as if it were only away.
test('a client stopped for good stops the clock of the notice', () => {
  vi.useFakeTimers();
  connect();
  for (const handler of handlers.get('connecting') ?? []) handler({});
  for (const handler of handlers.get('disconnected') ?? []) handler({});
  vi.advanceTimersByTime(downAfter.ms);
  expect(realtimeDown.get()).toBe(false);
});
