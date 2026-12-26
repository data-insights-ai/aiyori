// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { waitFor } from '@testing-library/react';
import { Centrifuge, State } from 'centrifuge';

import { http } from '../mocks/http';
import { mockRealtime } from '../mocks/realtime';
import { server } from '../mocks/server';
import type { RealtimeEvent } from './contract';
import { realtimeSource, restartRealtime, setRealtimeSource } from './source';
import { downAfter } from './status';

// The client loads on demand; under a full run's load that alone can
// outlast a wait, so it is loaded before the tests time anything.
await import('./centrifuge');

/** The WebSockets Centrifuge opened, and which of them it closed. */
const sockets: { url: string; closed: boolean }[] = [];
class FakeWebSocket {
  static readonly OPEN = 1;
  readyState = 0;
  binaryType = '';
  onopen: (() => void) | null = null;
  onclose: ((e: { code: number; reason: string }) => void) | null = null;
  onerror: (() => void) | null = null;
  onmessage: ((e: { data: string }) => void) | null = null;
  private readonly entry: { url: string; closed: boolean };
  constructor(url: string) {
    this.entry = { url, closed: false };
    sockets.push(this.entry);
  }
  send() {
    // The first test needs only that a connection is opened, not the protocol.
  }
  close() {
    this.entry.closed = true;
  }
}

// Each client the tests connected. One left connecting reconnects on its own,
// later and in other files, through jsdom's WebSocket, which fails: each
// failed connect counts toward realtime being down (status.ts) in whatever
// test runs then, as a worker runs file after file on the same modules
// (vite.config.ts, isolate).
const clients = vi.spyOn(Centrifuge.prototype, 'connect');
afterAll(() => {
  clients.mockRestore();
});
/** The test's subscriptions, ended after it. */
const stops: (() => void)[] = [];
afterEach(() => {
  vi.useRealTimers();
  for (const stop of stops.splice(0)) stop();
  restartRealtime();
  // Closed and reset before the check, so a failing check leaves no
  // connection behind for the next file either.
  const left = (clients.mock.contexts as Centrifuge[]).filter(
    (c) => c.state !== State.Disconnected,
  );
  const states = left.map((c) => c.state);
  for (const c of left) c.disconnect();
  clients.mockClear();
  setRealtimeSource(mockRealtime);
  vi.unstubAllGlobals();
  expect(states, 'clients the test left connected or connecting').toEqual([]);
});

// The topics of the signed-in frame ask at once, as the page starts: one
// connection for them all, the one that signing in again restarts.
test('topics asked for at once share one source', async () => {
  setRealtimeSource(undefined);
  const sources = await Promise.all([realtimeSource(), realtimeSource(), realtimeSource()]);
  expect(new Set(sources).size).toBe(1);
  expect(await realtimeSource()).toBe(sources[0]);
});

test('signing in again in the same tab connects anew with the new session’s token', async () => {
  sockets.length = 0;
  vi.stubGlobal('WebSocket', FakeWebSocket);
  const tokens: string[] = [];
  let session = 'ada-1';
  server.use(
    http.get('/realtime/token', ({ response }) => {
      tokens.push(session);
      return response(200).json({ token: session, expiresAt: '2026-12-04T10:00:00Z' });
    }),
  );
  setRealtimeSource(undefined);
  const stop = (await realtimeSource()).subscribe('user:ada', () => undefined);
  await waitFor(() => {
    expect(sockets).toHaveLength(1);
  });
  expect(tokens).toEqual(['ada-1']);

  // Signing out unmounts the topics, then forgets the account.
  stop();
  restartRealtime();
  expect(sockets[0]?.closed).toBe(true);
  // Signing in: forgotten again, then the signed-in frame follows its topics.
  session = 'ada-2';
  restartRealtime();
  stops.push((await realtimeSource()).subscribe('user:ada', () => undefined));
  await waitFor(() => {
    expect(sockets).toHaveLength(2);
  });
  expect(tokens).toEqual(['ada-1', 'ada-2']);
  expect(sockets[1]?.closed).toBe(false);
});

type Command = { id: number; connect?: unknown; subscribe?: { channel: string } };

/** A server that speaks enough of Centrifuge's JSON protocol: it answers
 * the connect with the account's own topic, subscribed by the server, and
 * each subscribe with success. */
const wire: { commands: Command[]; push: (frame: unknown) => void } = {
  commands: [],
  push: () => undefined,
};
class CentrifugeSocket extends FakeWebSocket {
  constructor(url: string) {
    super(url);
    wire.push = (frame) => this.onmessage?.({ data: JSON.stringify(frame) });
    queueMicrotask(() => {
      this.readyState = 1;
      this.onopen?.();
    });
  }
  override send(data = '') {
    for (const line of data.split('\n').filter(Boolean)) {
      const command = JSON.parse(line) as Command;
      wire.commands.push(command);
      if (command.connect)
        wire.push({
          id: command.id,
          connect: {
            client: 'c1',
            version: '0.0.0',
            subs: {
              'user:ada': { recoverable: true, epoch: 'e1', offset: 0 },
              'head:big': { recoverable: true, epoch: 'e2', offset: 0 },
            },
          },
        });
      else if (command.subscribe) wire.push({ id: command.id, subscribe: {} });
    }
  }
}

test('the account’s own topic comes from the server; only a conversation on screen is subscribed', async () => {
  wire.commands = [];
  vi.stubGlobal('WebSocket', CentrifugeSocket);
  server.use(
    http.get('/realtime/token', ({ response }) =>
      response(200).json({ token: 'ada', expiresAt: '2026-12-05T10:00:00Z' }),
    ),
  );
  setRealtimeSource(undefined);
  const source = await realtimeSource();
  const own: RealtimeEvent[] = [];
  const shown: RealtimeEvent[] = [];
  stops.push(
    source.subscribe('user:ada', (e) => own.push(e)),
    source.subscribe('channel:c1', (e) => shown.push(e)),
  );
  await waitFor(() => {
    expect(wire.commands.some((c) => c.subscribe?.channel === 'channel:c1')).toBe(true);
  });
  // No subscribe of the client's for its own topic: the server made it.
  expect(wire.commands.filter((c) => c.subscribe).map((c) => c.subscribe?.channel)).toEqual([
    'channel:c1',
  ]);

  wire.push({
    push: {
      channel: 'user:ada',
      pub: { data: { type: 'channel.advanced', channelId: 'c2', seq: 7 }, offset: 1 },
    },
  });
  wire.push({
    push: { channel: 'channel:c1', pub: { data: { type: 'message.posted', channelId: 'c1' } } },
  });
  await waitFor(() => {
    expect(own).toEqual([{ type: 'channel.advanced', channelId: 'c2', seq: 7 }]);
    // What came between the page's read and the subscription was unheard:
    // the conversation is told opened, once, and then its events come.
    expect(shown).toEqual([
      { type: 'channel.opened', channelId: 'c1' },
      { type: 'message.posted', channelId: 'c1' },
    ]);
  });
  // A large conversation's head topic, which the server subscribed too,
  // is heard as the account's own.
  wire.push({
    push: {
      channel: 'head:big',
      pub: { data: { type: 'channel.advanced', channelId: 'big', seq: 3 }, offset: 1 },
    },
  });
  await waitFor(() => {
    expect(own.at(-1)).toEqual({ type: 'channel.advanced', channelId: 'big', seq: 3 });
  });
  expect(shown).toHaveLength(2);
  // Nothing refetches everything: nothing was missed on a first connection.
  expect([...own, ...shown].some((e) => e.type === 'resync')).toBe(false);
});

/** A WebSocket that cannot reach the server: it closes as it opens. */
class UnreachableSocket extends FakeWebSocket {
  constructor(url: string) {
    super(url);
    queueMicrotask(() => {
      this.onclose?.({ code: 1006, reason: '' });
    });
  }
}

/** Follows a topic over a server whose sockets cannot be reached, with
 * the client's waits between attempts on a clock the test moves; the
 * proxy answers for its token the first time when `proxys` is given.
 * Returns how often the token was asked for. */
async function followUnreachable(proxys?: Response) {
  sockets.length = 0;
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
  vi.stubGlobal('WebSocket', UnreachableSocket);
  const asked = { count: 0 };
  server.use(
    http.get('/realtime/token', ({ response }) =>
      ++asked.count === 1 && proxys
        ? response.untyped(proxys)
        : response(200).json({ token: 'ada', expiresAt: '2026-12-05T10:00:00Z' }),
    ),
  );
  setRealtimeSource(undefined);
  stops.push((await realtimeSource()).subscribe('user:ada', () => undefined));
  return asked;
}

/** The next failed attempt of the client the source opened last; once it
 * is heard, the client waits on its clock for the next one. */
function nextFailure(): Promise<void> {
  const client = clients.mock.contexts.at(-1) as Centrifuge;
  return new Promise((resolve) => {
    client.once('error', () => {
      resolve();
    });
  });
}

// Only an attempt made at once counts: the clock stands still.
test('a client that cannot connect tries again at once when the person returns to the tab', async () => {
  await followUnreachable();
  await nextFailure();
  const before = sockets.length;
  const failed = nextFailure();
  window.dispatchEvent(new Event('focus'));
  await failed;
  expect(sockets).toHaveLength(before + 1);
});

// While the server restarts its proxy answers 502, and one that asks for a
// sign-in of its own a 401 or 403: the token is asked for again after the
// client's wait, not given up as the server's own refusal is.
test.each([
  ['502', () => new Response('Bad Gateway', { status: 502 })],
  ['401', () => Response.json({ error: 'log in first' }, { status: 401 })],
  ['403', () => Response.json({ error: 'not from here' }, { status: 403 })],
])('a token the proxy answered for with %s is asked for again', async (_, answer) => {
  const asked = await followUnreachable(answer());
  await nextFailure();
  expect(asked.count).toBe(1);
  const failed = nextFailure();
  vi.advanceTimersByTime(downAfter.ms);
  await failed;
  expect(asked.count).toBe(2);
});
