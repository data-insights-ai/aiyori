// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Centrifuge, State, type Subscription, UnauthorizedError } from 'centrifuge';

import { api } from '../api/client';
import { serversProblem } from '../api/problem';
import {
  type RealtimeEvent,
  type RealtimeSource,
  connectionTopic,
  isRealtimeEvent,
} from './contract';
import {
  connectionLost,
  connectionStopped,
  connectionUp,
  downAfter,
  outageMark,
  outageSince,
} from './status';

const path = '/api/v1/realtime/connection';
/** The server's refusal for good of a connection whose session ended
 * (centrifuge's DisconnectPermissionDenied, the api's connect and refresh
 * policies): the one code after which connecting anew can help, with the
 * session the browser holds now. */
const sessionEnded = 3507;

/** The topics the server subscribes the connection to itself: the
 * account's own, and the head topics of its large conversations
 * (head:<id>), on which it hears how each stands. The client makes no
 * subscription for them and hears them on the connection. */
const serverSide = (topic: string) => topic.startsWith('user:') || topic === connectionTopic;

/** Hears the connection's own news while it is the current one: that it
 * opened or failed to (status.ts), with its client id (connection.opened, which the page names the
 * people it shows for), and the messages the server sends it on no topic
 * (presence.states); and notices a connection the network dropped unseen
 * (checkConnection). */
function hearConnection(
  c: Centrifuge,
  current: () => boolean,
  opened: (id: string | undefined) => void,
  tell: (event: RealtimeEvent) => void,
) {
  checkConnection(c, current);
  c.on('connected', (ctx) => {
    if (!current()) return;
    connectionUp();
    opened(ctx.client);
    tell({ type: 'connection.opened', connectionId: ctx.client });
  });
  c.on('message', (ctx) => {
    if (current() && isRealtimeEvent(ctx.data)) tell(ctx.data);
  });
  c.on('disconnected', () => {
    if (!current()) return;
    opened(undefined);
    connectionStopped();
  });
  // Lost, or not made yet: long enough, and realtime counts as down
  // (status.ts). A failed attempt while connecting says the same.
  c.on('connecting', () => {
    if (current()) connectionLost();
  });
  c.on('error', () => {
    if (current() && c.state !== State.Connected) connectionLost();
  });
}

/** The longest wait between two attempts to connect: centrifuge-js waits
 * up to 20 s by default, which keeps a page without events that long after
 * the server is back. Half of how long a loss may last before the page
 * says so, so an outage that ends in time is ridden out unseen. The waits
 * are random (full jitter), so the clients of a restarted server do not
 * all come back at once. */
const maxReconnectDelay = downAfter.ms / 2;

let networkEvents: EventTarget | undefined;

/** The browser's online and offline events for the client, and an online
 * one when the person comes back to the tab (visible or focused). On
 * online, centrifuge-js tries to connect at once instead of waiting out
 * its delay, if it is connecting; when it is up, checkConnection asks
 * whether it still is. A tab whose laptop slept, or whose network changed
 * without an offline event (a Wi-Fi switch, a VPN), is back the moment the
 * person looks, or in Chromium the moment the browser sees another network
 * (navigator.connection). One target for every client: the client removes
 * its listeners when it is closed. */
function networkEventsOf(): EventTarget {
  if (networkEvents) return networkEvents;
  const target = new EventTarget();
  const tell = (type: string) => {
    target.dispatchEvent(new Event(type));
  };
  const returned = () => {
    if (document.visibilityState === 'visible' && navigator.onLine) tell('online');
  };
  window.addEventListener('online', () => {
    tell('online');
  });
  window.addEventListener('offline', () => {
    tell('offline');
  });
  document.addEventListener('visibilitychange', returned);
  window.addEventListener('focus', returned);
  // Chromium fires change for every new estimate of speed too; only another
  // kind of network may have left a connection behind.
  const connection = (
    navigator as { connection?: EventTarget & { type?: string; effectiveType?: string } }
  ).connection;
  let kind = `${connection?.type ?? ''}/${connection?.effectiveType ?? ''}`;
  connection?.addEventListener('change', () => {
    const now = `${connection.type ?? ''}/${connection.effectiveType ?? ''}`;
    if (now === kind) return;
    kind = now;
    returned();
  });
  networkEvents = target;
  return target;
}

/** centrifuge-js's code for a call the server did not answer in time. */
const unanswered = 1;

/** How often the page reads the clock to notice it slept (tests move a
 * fake clock past it), and how far the clock may move between two reads
 * before the page counts it as a wake. A sleeping laptop's timers stand
 * still while its clock goes on, so the first read after a wake sees the
 * jump. The gap stays well above a busy page's delays. Hidden tabs are not
 * asked: the browser holds their timers back up to a minute, and their
 * return to view asks anyway. */
export const wakeCheck = { everyMs: 5_000, gapMs: 15_000 };

/** Asks the server whether a connection the client counts as up still
 * carries anything, when the browser comes back online or the person to
 * the tab (the online events of networkEventsOf). A network that went away
 * without an offline event (a Wi-Fi that came back, a VPN, a new address)
 * leaves a connection the server has dropped while the client waits for
 * its next ping, up to 35 s (the server pings every 25 s, the client
 * allows 10 s more), and the page misses every event meanwhile. Any answer
 * will do: the server offers no method to call, and its refusal comes on
 * the connection too (a no-op method and a shorter server ping wait for
 * rho-kit, https://github.com/bds421/rho-kit/issues/181). No answer
 * within the client's timeout: the client connects anew, and the topics
 * recover what they missed or refetch. One question at a time.
 *
 * A laptop that slept and woke, perhaps on another network, may tell the
 * page nothing at all, and the client's own wait for the ping stood still
 * with its timers: the page then connects anew as soon as it sees the
 * clock jump (wakeCheck), without asking, as a connection that slept that
 * long is gone. After a sleep longer than the server keeps history, the
 * topics cannot recover and refetch (resync). */
function checkConnection(c: Centrifuge, current: () => boolean) {
  const network = networkEventsOf();
  const anew = () => {
    c.disconnect();
    c.connect();
  };
  let asking = false;
  const ask = async () => {
    if (asking || !current() || c.state !== State.Connected) return;
    asking = true;
    try {
      await c.rpc('alive', null);
    } catch (error) {
      if ((error as { code?: number }).code === unanswered && current()) anew();
    } finally {
      asking = false;
    }
  };
  const check = () => {
    void ask();
  };
  network.addEventListener('online', check);
  // A jump counts only between two reads of a visible page: a hidden tab's
  // timers are held back (up to a minute), and its return asks instead.
  let read = Date.now();
  let wasVisible = document.visibilityState === 'visible';
  const tick = setInterval(() => {
    if (!current()) {
      clearInterval(tick);
      network.removeEventListener('online', check);
      return;
    }
    const now = Date.now();
    const visible = document.visibilityState === 'visible';
    const woke = wasVisible && visible && now - read > wakeCheck.gapMs;
    read = now;
    wasVisible = visible;
    if (woke && c.state === State.Connected) anew();
  }, wakeCheck.everyMs);
}

/** Hears the topics the server subscribed the connection to: their events
 * come on the connection, and after a reconnect each says whether the
 * events in between were recovered; if not, its listeners refetch. So do
 * they for a topic first heard as the connection comes back from an
 * outage, which the page read before; not for one first heard later on
 * a connection that is up, such as a conversation that just grew large. */
function hearServerSide(c: Centrifuge, tell: (topic: string, event: RealtimeEvent) => void) {
  const seen = new Set<string>();
  // The outages up to the last time the connection came up (at first: up
  // to when it was opened, after the page's read).
  let outages = outageMark();
  // Whether the connect being heard followed an outage: the server sends
  // its topics right after the connected event, in the same task.
  let cameBack = false;
  c.on('connected', () => {
    cameBack = outageSince(outages);
    outages = outageMark();
    queueMicrotask(() => {
      cameBack = false;
    });
  });
  c.on('publication', (ctx) => {
    if (isRealtimeEvent(ctx.data)) tell(ctx.channel, ctx.data);
  });
  c.on('subscribed', (ctx) => {
    const again = seen.has(ctx.channel);
    seen.add(ctx.channel);
    if (again ? !(ctx.wasRecovering && ctx.recovered) : cameBack)
      tell(ctx.channel, { type: 'resync' });
  });
}

/** Subscribes the client to a topic the browser asks for, once; its
 * events and the resync after an unrecovered reconnect go to tell. */
function subscribeTo(
  client: Centrifuge,
  topic: string,
  tell: (event: RealtimeEvent) => void,
): Subscription {
  const existing = client.getSubscription(topic);
  if (existing) return existing;
  const sub = client.newSubscription(topic);
  let subscribedBefore = false;
  const outages = outageMark();
  sub.on('publication', (ctx) => {
    if (isRealtimeEvent(ctx.data)) tell(ctx.data);
  });
  // After a reconnect the events in between are recovered, or lost: then
  // refetch instead. The first time, a message or a change of the
  // conversation may have come between the page's read and the
  // subscription, unheard: its newest messages and itself are read again
  // (channel.opened), and no more, as opening must not cost every request
  // twice. Asked for while realtime went down, it missed more: refetch.
  sub.on('subscribed', (ctx) => {
    if (subscribedBefore ? !(ctx.wasRecovering && ctx.recovered) : outageSince(outages))
      tell({ type: 'resync' });
    else if (!subscribedBefore && topic.startsWith('channel:'))
      tell({ type: 'channel.opened', channelId: topic.slice('channel:'.length) });
    subscribedBefore = true;
  });
  sub.subscribe();
  return sub;
}

/** The connection's token. Only the server's refusal of the session (401,
 * 403) stops the client for good; any other failure, the network's or
 * whatever the proxy answers itself, is an error after which centrifuge-js
 * tries again. */
async function sessionToken(): Promise<string> {
  const { data, error, response } = await api.GET('/realtime/token');
  const refused = serversProblem(error, response)?.status;
  if (refused === 401 || refused === 403) throw new UnauthorizedError('');
  if (!data) throw new Error(`realtime token: ${String(response.status)}`);
  return data.token;
}

/** One WebSocket for the page, opened on the first subscription. Topics are
 * counted, so two components may follow the same one.
 *
 * Every topic keeps its last events for a few minutes on the server. A
 * connection that comes back within that is sent what it missed
 * (recovered) and nothing refetches; one that could not be recovered tells
 * its listeners to refetch (resync). Client is the WebSocket client; a
 * test hands in a fake of it. */
export function centrifugeSource(Client: typeof Centrifuge = Centrifuge): RealtimeSource {
  let client: Centrifuge | undefined;
  // The client id of the connection that is up, for who follows the
  // connection's own topic after it opened.
  let opened: string | undefined;
  const listeners = new Map<string, Set<(event: RealtimeEvent) => void>>();

  const connect = () => {
    const scheme = window.location.protocol === 'https:' ? 'wss' : 'ws';
    const c = new Client(`${scheme}://${window.location.host}${path}`, {
      maxReconnectDelay,
      networkEventTarget: networkEventsOf(),
      getToken: sessionToken,
    });
    // A connection that was up and is refused because its session ended
    // would leave the tab without events until a reload. The browser may
    // hold a new session by now, signed in from another tab: everything
    // refetches, so who is signed in is asked again (nobody: sign-in), and a
    // new connection takes the current session's token. At most once per
    // connection that came up: one that never connects (no token: signed
    // out) or is refused for another reason is not retried, so nothing loops.
    let up = false;
    c.on('connected', () => {
      up = true;
    });
    hearConnection(
      c,
      () => client === c,
      (id) => {
        opened = id;
      },
      (event) => {
        for (const listener of listeners.get(connectionTopic) ?? []) listener(event);
      },
    );
    hearServerSide(c, (topic, event) => {
      // A large conversation's head says what the account's own topic
      // says of a small one: whoever follows that hears it.
      const heard = topic.startsWith('head:') ? [...listeners.keys()].filter(serverSide) : [topic];
      for (const to of heard) for (const listener of listeners.get(to) ?? []) listener(event);
    });
    c.on('disconnected', (ctx) => {
      if (!up || ctx.code !== sessionEnded || client !== c) return;
      up = false;
      restart();
      for (const set of listeners.values())
        for (const listener of set) listener({ type: 'resync' });
    });
    c.connect();
    return c;
  };

  const restart = () => {
    client?.disconnect();
    client = undefined;
    for (const topic of listeners.keys()) follow(topic);
  };

  /** Opens the connection; a server-side topic needs no more. */
  const follow = (topic: string) => {
    client ??= connect();
    if (!serverSide(topic))
      subscribeTo(client, topic, (event) => {
        for (const listener of listeners.get(topic) ?? []) listener(event);
      });
  };

  return {
    subscribe(topic, onEvent) {
      const set = listeners.get(topic) ?? new Set();
      set.add(onEvent);
      listeners.set(topic, set);
      follow(topic);
      const id = opened;
      if (topic === connectionTopic && id !== undefined)
        queueMicrotask(() => {
          onEvent({ type: 'connection.opened', connectionId: id });
        });
      return () => {
        set.delete(onEvent);
        if (set.size > 0) return;
        listeners.delete(topic);
        // The current connection's subscription: a restart replaced the first one.
        const sub = client?.getSubscription(topic);
        if (!sub) return;
        sub.unsubscribe();
        client?.removeSubscription(sub);
      };
    },
    restart,
  };
}
