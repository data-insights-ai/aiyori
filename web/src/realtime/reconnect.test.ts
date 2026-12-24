// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// After a drop the client waits between attempts, longer with each one
// that failed. The person who comes back to the tab, or whose browser comes
// back online, should not wait for the next attempt: the client tries at
// once. Its own online handler does that (centrifuge-js tries at once on
// online while it is connecting), so the source hands it the browser's
// events and an online one when the person returns or the browser sees
// another network. A connection the client still counts as up is asked
// then whether it still is.
import type { Centrifuge, Options } from 'centrifuge';

// Chromium's network information, which jsdom lacks: it tells of another
// network, as a Wi-Fi that came back, without an offline event.
const connection = Object.assign(new EventTarget(), { type: 'wifi', effectiveType: '4g' });
Object.defineProperty(navigator, 'connection', { value: connection, configurable: true });

// Test files share modules (isolate: false): a fresh copy, so the page's
// network events are made after the network information above.
vi.resetModules();
const { centrifugeSource, wakeCheck } = await import('./centrifuge');
const { downAfter, realtimeDown, resetRealtimeStatus } = await import('./status');

const options: Partial<Options>[] = [];
type Handler = (ctx: { client?: string }) => void;
const handlers = new Map<string, Handler[]>();
const clients: FakeCentrifuge[] = [];
class FakeCentrifuge {
  state = 'connecting';
  /** How the server answers a call. */
  answer: () => Promise<unknown> = () => Promise.resolve({});
  asked: Promise<unknown>[] = [];
  remade = 0;
  constructor(_url: string, opts: Partial<Options>) {
    options.push(opts);
    clients.push(this);
  }
  on(event: string, handler: Handler) {
    handlers.set(event, [...(handlers.get(event) ?? []), handler]);
  }
  rpc() {
    const asked = this.answer();
    this.asked.push(asked);
    return asked;
  }
  disconnect() {
    this.state = 'disconnected';
  }
  connect() {
    // The test plays the server.
    if (this.state === 'disconnected') this.remade++;
    this.state = 'connecting';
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
  clients.length = 0;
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

// A connection looks at its clock for as long as the page lives: a real
// interval would still run when the next file's page is gone.
beforeEach(() => {
  vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] });
});

afterEach(() => {
  resetRealtimeStatus();
  vi.useRealTimers();
  vi.restoreAllMocks();
});

test('the client tries at once when the person returns to the tab or the browser to a network', () => {
  const heard = connect();
  window.dispatchEvent(new Event('offline'));
  window.dispatchEvent(new Event('online'));
  document.dispatchEvent(new Event('visibilitychange'));
  window.dispatchEvent(new Event('focus'));
  // A new estimate of speed is no other network; another kind is.
  connection.dispatchEvent(new Event('change'));
  connection.type = 'ethernet';
  connection.dispatchEvent(new Event('change'));
  expect(heard).toEqual(['offline', 'online', 'online', 'online', 'online']);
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

/** The fake client, connected, with the server answering as answer says. */
function connectedClient(answer: () => Promise<unknown>) {
  connect();
  const client = clients[0];
  if (!client) throw new Error('no client');
  client.state = 'connected';
  client.answer = answer;
  return client;
}

/** centrifuge-js's error of a call, with its code. */
const refusal = (code: number, message: string) => Object.assign(new Error(message), { code });

/** Waits until the client's calls are answered, and what follows them ran. */
async function answered(client: FakeCentrifuge) {
  await Promise.allSettled(client.asked);
  await Promise.resolve();
}

// A network that went away without the browser saying so (a Wi-Fi that
// came back, a VPN, a new address) leaves a connection the client still
// counts as up while the server has dropped it: nothing arrives until the
// client misses the server's ping, up to 35 s later. When the person comes
// back to the tab or the browser online, the client asks the server, and a
// connection that does not answer is made anew and recovers what it missed.
test('a connection that no longer answers is made anew when the person returns', async () => {
  const client = connectedClient(() => Promise.reject(refusal(1, 'timeout')));
  window.dispatchEvent(new Event('focus'));
  await answered(client);
  expect(client.asked).toHaveLength(1);
  expect(client.remade).toBe(1);
});

test('a connection that answers is kept, whatever the answer', async () => {
  // The server offers no method to call: its refusal is an answer too.
  const client = connectedClient(() => Promise.reject(refusal(108, 'not available')));
  window.dispatchEvent(new Event('online'));
  await answered(client);
  expect(client.asked).toHaveLength(1);
  expect(client.remade).toBe(0);
});

// A laptop that slept (its timers stood still, its wall clock went on) and
// woke on another network keeps a connection the client counts as up,
// though the server dropped it long ago, and the tab may say nothing: no
// focus, no visibility change, no online event. The client sees the jump
// of the clock and connects anew at once; the topics then recover what
// they missed, or refetch when the server's history no longer has it.
test('a page that wakes from sleep connects anew at once', () => {
  vi.useFakeTimers();
  const client = connectedClient(() => Promise.resolve({}));
  vi.setSystemTime(Date.now() + 15 * 60_000);
  vi.advanceTimersByTime(wakeCheck.everyMs);
  expect(client.remade).toBe(1);
});

test('a page awake keeps its connection', () => {
  vi.useFakeTimers();
  const client = connectedClient(() => Promise.resolve({}));
  vi.advanceTimersByTime(10 * wakeCheck.everyMs);
  expect(client.remade).toBe(0);
});

// A tab left in the background has its timers held back by the browser
// (up to a minute): the first read after it is shown again sees a gap,
// which is no sleep. Its return asks the server instead (focus).
test('a tab shown again after the background keeps its connection', () => {
  vi.useFakeTimers();
  const visibility = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden');
  const client = connectedClient(() => Promise.resolve({}));
  vi.advanceTimersByTime(wakeCheck.everyMs);
  vi.setSystemTime(Date.now() + 60_000);
  visibility.mockReturnValue('visible');
  vi.advanceTimersByTime(wakeCheck.everyMs);
  expect(client.remade).toBe(0);
});
