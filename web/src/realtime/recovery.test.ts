// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// After a reconnect a topic's events in between are recovered or lost; its
// listeners refetch (resync) only when they were lost, or when the topic is
// first subscribed after realtime was down, as the page read before that;
// a topic the server adds later to a connection that is up does not.
import type { Centrifuge } from 'centrifuge';

import { centrifugeSource } from './centrifuge';
import type { RealtimeEvent } from './contract';
import { connectionLost, downAfter, resetRealtimeStatus } from './status';

interface Subscribed {
  channel?: string;
  wasRecovering?: boolean;
  recovered?: boolean;
  client?: string;
}
type Handler = (ctx: Subscribed) => void;

/** An emitter as the real client and its subscriptions are. */
class Emitter {
  readonly handlers = new Map<string, Handler[]>();
  on(event: string, handler: Handler) {
    this.handlers.set(event, [...(this.handlers.get(event) ?? []), handler]);
  }
  emit(event: string, ctx: Subscribed) {
    for (const handler of this.handlers.get(event) ?? []) handler(ctx);
  }
}

const clients: FakeCentrifuge[] = [];
class FakeCentrifuge extends Emitter {
  readonly subs = new Map<string, Emitter & { subscribe: () => void }>();
  constructor() {
    super();
    clients.push(this);
  }
  connect() {
    // The test plays the server.
  }
  getSubscription(topic: string) {
    return this.subs.get(topic) ?? null;
  }
  newSubscription(topic: string) {
    const sub = Object.assign(new Emitter(), { subscribe: () => undefined });
    this.subs.set(topic, sub);
    return sub;
  }
}

const first = { wasRecovering: false, recovered: false };
const recovered = { wasRecovering: true, recovered: true };
const lost = { wasRecovering: true, recovered: false };

function follow(topic: string) {
  clients.length = 0;
  const events: RealtimeEvent[] = [];
  centrifugeSource(FakeCentrifuge as unknown as typeof Centrifuge).subscribe(topic, (event) =>
    events.push(event),
  );
  const client = clients[0];
  if (!client) throw new Error('no client');
  const subscribed = (ctx: Subscribed, channel = topic) => {
    const sub = client.subs.get(channel);
    if (sub) sub.emit('subscribed', ctx);
    else client.emit('subscribed', { ...ctx, channel });
  };
  // The connection comes up; the server's topics follow in the same task.
  const connected = () => {
    client.emit('connected', { client: 'c' });
  };
  return { events, subscribed, connected };
}

// A connection looks at its clock for as long as the page lives: a real
// interval would still run when the next file's page is gone.
const holdInterval = () => vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] });
beforeEach(() => {
  holdInterval();
});

/** The connection is lost for long enough to count as down. */
function goDown() {
  vi.useFakeTimers();
  connectionLost();
  vi.advanceTimersByTime(downAfter.ms);
  holdInterval();
}

afterEach(() => {
  resetRealtimeStatus();
  vi.useRealTimers();
});

test.each(['user:ada', 'channel:c1'])(
  '%s refetches only when the events in between were lost',
  (topic) => {
    const { events, subscribed, connected } = follow(topic);
    connected();
    subscribed(first);
    connected();
    subscribed(recovered);
    expect(events.filter((e) => e.type === 'resync')).toEqual([]);
    connected();
    subscribed(lost);
    expect(events.filter((e) => e.type === 'resync')).toEqual([{ type: 'resync' }]);
  },
);

test.each(['user:ada', 'channel:c1'])(
  '%s first subscribed after realtime was down refetches',
  (topic) => {
    goDown();
    const { events, subscribed, connected } = follow(topic);
    connected();
    subscribed(first);
    expect(events.filter((e) => e.type === 'resync')).toEqual([{ type: 'resync' }]);
  },
);

test('a topic asked for while up and first subscribed after an outage refetches', () => {
  const { events, subscribed, connected } = follow('channel:c1');
  goDown();
  connected();
  subscribed(first);
  expect(events).toEqual([{ type: 'resync' }]);
});

test('a topic the server adds while the connection is up refetches nothing, even after an earlier outage', async () => {
  const { events, subscribed, connected } = follow('user:ada');
  connected();
  subscribed(first);
  goDown();
  connected();
  subscribed(recovered);
  // The connection is up; later a conversation grows large and the server
  // subscribes it to the conversation's head.
  await Promise.resolve();
  subscribed(first, 'head:c1');
  expect(events.filter((e) => e.type === 'resync')).toEqual([]);
});

test('a topic the server adds as the connection comes back from an outage refetches', () => {
  const { events, subscribed, connected } = follow('user:ada');
  connected();
  subscribed(first);
  goDown();
  connected();
  subscribed(recovered);
  subscribed(first, 'head:c1');
  expect(events.filter((e) => e.type === 'resync')).toEqual([{ type: 'resync' }]);
});
