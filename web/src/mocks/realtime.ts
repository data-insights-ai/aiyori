// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type RealtimeEvent, type RealtimeSource, connectionTopic } from '../realtime/contract';

/** The client id of the mock's one connection. */
export const mockConnectionId = 'mock-connection';

const listeners = new Map<string, Set<(event: RealtimeEvent) => void>>();

/** One change of a channel at its position, as listChannelChanges lists it. */
export interface MockChange {
  seq: number;
  kind: string;
  messageId?: string;
  threadRootId?: string;
}

/** What one person was told on their own topic, as syncChanges lists it. */
export interface MockPersonal {
  kind: string;
  channelId?: string;
  messageId?: string;
  threadRootId?: string;
}

/** What the mock's realtime emitted, as the server keeps it: each
 * channel's changes at their positions, oldest first, with the stamp of
 * the newest, and what each person was told. A stamp counts every kept
 * emit and stands for the server's sync cursor. */
const log = {
  stamp: 0,
  changes: new Map<string, { stamp: number; items: MockChange[] }>(),
  personal: [] as { userId: string; stamp: number; change: MockPersonal }[],
};

/** The channel's changes after a position and its position now. */
export function mockChangesSince(channelId: string, since: number) {
  const all = log.changes.get(channelId)?.items ?? [];
  return { items: all.filter((c) => c.seq > since), seq: all.length };
}

/** What changed after a stamp: the channels with their changes, what the
 * person was told, and the stamp now. */
export function mockSyncSince(userId: string, stamp: number) {
  return {
    stamp: log.stamp,
    channels: [...log.changes.entries()]
      .filter(([, c]) => c.stamp > stamp)
      .map(([channelId, c]) => ({ channelId, items: c.items })),
    personal: log.personal
      .filter((p) => p.userId === userId && p.stamp > stamp)
      .map((p) => p.change),
  };
}

/** Forgets what was emitted; the chat mock's reset calls it. */
export function resetMockChanges() {
  log.stamp = 0;
  log.changes.clear();
  log.personal = [];
}

function ids(event: RealtimeEvent) {
  return {
    ...(event.messageId && { messageId: event.messageId }),
    ...(event.threadRootId && { threadRootId: event.threadRootId }),
  };
}

/** Keeps an event of a channel's own topic at the channel's next position,
 * and one of a person's own topic for that person; typing and
 * a caret in a document are kept nowhere. */
function kept(topic: string, event: RealtimeEvent): RealtimeEvent {
  if (event.type === 'typing.started' || event.type === 'document.caret') return event;
  if (topic.startsWith('user:')) {
    const change = { kind: event.type, ...(event.channelId && { channelId: event.channelId }) };
    log.personal.push({
      userId: topic.slice('user:'.length),
      stamp: ++log.stamp,
      change: { ...change, ...ids(event) },
    });
    return event;
  }
  if (!event.channelId || topic !== `channel:${event.channelId}`) return event;
  const channel = log.changes.get(event.channelId) ?? { stamp: 0, items: [] };
  const seq = channel.items.length + 1;
  channel.items.push({ seq, kind: event.type, ...ids(event) });
  channel.stamp = ++log.stamp;
  log.changes.set(event.channelId, channel);
  return { ...event, seq };
}

/** What changes what a list of conversations shows of one beyond a new
 * message: its members hear of these on their own topic, whether they
 * look at it or not. */
const listChanges = new Set([
  'message.deleted',
  'channel.updated',
  'channel.private',
  'member.added',
  'member.removed',
  'messages.expired',
]);

/** What an emit says of its event beyond what the server sends: a reply
 * that is shown in the channel too, an answer that closed with it. */
export interface MockHint {
  alsoInChannel?: boolean;
  closed?: boolean;
}

/** What an emit of a message's event says beyond it: whether the message
 * is shown in the channel too, and whether it is an answer that closed
 * with this update, which is when an answer is news. */
export function mockHint(
  type: string,
  m: { alsoInChannel?: boolean; answer?: { closedAt?: string } },
): MockHint {
  const closed = type === 'answer.updated' && Boolean(m.answer?.closedAt);
  return { alsoInChannel: m.alsoInChannel === true, closed };
}

/** What the server tells people on their own topic of a change on a
 * conversation's: how the conversation stands now (channel.advanced) when
 * what a list shows of it changed, and that a thread got news
 * (thread.advanced) for a reply or an answer that closed in it; a reply
 * shown in the channel too is both. The mock tells everyone who follows
 * an own topic: only the person signed in does. */
function told(event: RealtimeEvent, hint: MockHint): RealtimeEvent[] {
  const { channelId, threadRootId, seq } = event;
  if (!channelId || seq === undefined) return [];
  const posted = event.type === 'message.posted';
  const news = posted || event.type === 'messages.imported' || Boolean(hint.closed);
  // A reply that stayed in its thread changes nothing a list shows.
  const shown = !threadRootId || Boolean(hint.alsoInChannel);
  const out: RealtimeEvent[] = [];
  if (news && shown) out.push({ type: 'channel.advanced', channelId, seq, lastMsgSeq: seq });
  else if (listChanges.has(event.type) && (event.type !== 'message.deleted' || shown))
    out.push({ type: 'channel.advanced', channelId, seq, lastMetaSeq: seq });
  if (threadRootId && (posted || hint.closed))
    out.push({ type: 'thread.advanced', channelId, threadRootId });
  return out;
}

/** The realtime server of the mocks: the chat mock emits what Centrifuge
 * would, and tests emit what someone else's change would. */
export const mockRealtime: RealtimeSource & {
  /** How often the app restarted the connection, for tests. */
  restarts: number;
  emit(topic: string, event: RealtimeEvent, hint?: MockHint): void;
  topics(): string[];
} = {
  subscribe(topic, onEvent) {
    const set = listeners.get(topic) ?? new Set();
    set.add(onEvent);
    listeners.set(topic, set);
    // The connection is up from the start: its own topic hears so at once.
    if (topic === connectionTopic)
      queueMicrotask(() => {
        if (set.has(onEvent))
          onEvent({ type: 'connection.opened', connectionId: mockConnectionId });
      });
    return () => {
      set.delete(onEvent);
      if (set.size === 0) listeners.delete(topic);
    };
  },
  restarts: 0,
  restart() {
    this.restarts++;
  },
  emit(topic, event, hint = {}) {
    const sent = kept(topic, event);
    for (const listener of listeners.get(topic) ?? []) listener(sent);
    for (const own of told(sent, hint))
      for (const [followed, set] of listeners)
        if (followed.startsWith('user:')) for (const listener of set) listener(own);
  },
  topics() {
    return [...listeners.keys()];
  },
};
