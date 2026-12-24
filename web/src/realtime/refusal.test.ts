// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Centrifuge } from 'centrifuge';

import { centrifugeSource } from './centrifuge';
import type { RealtimeEvent } from './contract';

/** Each client the source opened: its event handlers and whether it was
 * closed, so the test plays the server. */
const clients: FakeCentrifuge[] = [];
class FakeCentrifuge {
  // Like the real client, an EventEmitter: every handler of an event runs.
  readonly handlers = new Map<string, ((ctx: { code: number }) => void)[]>();
  closed = false;
  constructor() {
    clients.push(this);
  }
  on(event: string, handler: (ctx: { code: number }) => void) {
    this.handlers.set(event, [...(this.handlers.get(event) ?? []), handler]);
  }
  emit(event: string, code = 0) {
    for (const handler of this.handlers.get(event) ?? []) handler({ code });
  }
  connect() {
    // The test says when the connection is up or refused.
  }
  disconnect() {
    this.closed = true;
    this.emit('disconnected', 0);
  }
  getSubscription() {
    return null;
  }
  newSubscription() {
    return { on: () => undefined, subscribe: () => undefined };
  }
}

/** A source following one topic, with its events and its first client. */
function following() {
  clients.length = 0;
  const events: RealtimeEvent[] = [];
  centrifugeSource(FakeCentrifuge as unknown as typeof Centrifuge).subscribe('user:ada', (event) =>
    events.push(event),
  );
  return { events, client: clients[0] };
}

// A connection looks at its clock for as long as the page lives: a real
// interval would still run when the next file's page is gone.
beforeEach(() => {
  vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] });
});

afterEach(() => {
  vi.useRealTimers();
});

// Signing out in one tab ends the session the other tabs' connections
// were made with: the server refuses them for good (3507). Such a tab asks
// again who is signed in and connects anew, with the session the browser
// holds now, instead of staying without events until a reload.
test('a connection refused for good refetches everything and connects anew, once', () => {
  const { events, client: first } = following();
  first?.emit('connected');
  first?.emit('disconnected', 3507);

  expect(events).toEqual([{ type: 'resync' }]);
  expect(clients).toHaveLength(2);
  // Signed out meanwhile: the new connection gets no token and stays down.
  clients[1]?.emit('disconnected', 1);
  expect(clients).toHaveLength(2);
  expect(events).toHaveLength(1);
});

// A server that keeps refusing for another reason (a bad request, too many
// errors) or refuses before the connection came up gets no new connection:
// only the end of the session is worth connecting anew for, once per
// connection that was up.
test('other refusals and repeated ones do not connect anew', () => {
  const { events, client } = following();
  client?.emit('disconnected', 3507);
  client?.emit('connected');
  client?.emit('disconnected', 3501);
  client?.emit('disconnected', 3509);
  expect(clients).toHaveLength(1);

  client?.emit('connected');
  client?.emit('disconnected', 3507);
  client?.emit('disconnected', 3507);
  expect(clients).toHaveLength(2);
  expect(events).toEqual([{ type: 'resync' }]);
});
