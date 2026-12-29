// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { QueryClient, QueryKey } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { keepTrying } from '../../../api/keepTrying';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { accountSignal, onForgetAccount } from '../../identity';
import { markedHere } from '../encryptedHere';
import { type Channel, chatKeys, markedAsHere } from '../queries';
import { heldThreads, movedThreads, refreshThreads, threadsAnew, threadsShown } from './threads';

type Sync = components['schemas']['Sync'];

// The list of conversations and the followed threads follow their
// positions (ADR 0032): an event that says one of them moved does not
// refetch a list, it asks syncChanges what moved since this browser's
// cursor and refetches the entries and threads whose position moved or
// that a personal change names, by id.

/** Not a query: an event's "how the caller's conversations stand moved",
 * with the conversation it names, whose entry refetches whatever the sync
 * says; it follows the positions (followPositions). */
export function positionsKey(channelId?: string): QueryKey {
  return channelId ? ['chat', 'positions', channelId] : ['chat', 'positions'];
}

/** Not a query: an event's "a followed thread moved", whose thread
 * refetches whatever the sync says (followPositions). */
export function threadPositionsKey(rootId: string): QueryKey {
  return ['chat', 'positions', 'thread', rootId];
}

/** What a positions key names: a conversation or a thread, '' for none. */
export interface Named {
  channel: string;
  thread: string;
}

/** The positions a key follows: undefined for another key, else what it
 * names. */
export function positionsOf(key: QueryKey): Named | undefined {
  if (key[0] !== 'chat' || key[1] !== 'positions') return undefined;
  if (key[2] === 'thread') return { channel: '', thread: String(key[3]) };
  return { channel: typeof key[2] === 'string' ? key[2] : '', thread: '' };
}

/** Personal changes that change an entry of the list, besides its head. */
const entryChanges = new Set(['channels.changed', 'channel.read', 'mention.added']);

interface Asked {
  channels: Set<string>;
  threads: Set<string>;
  /** The time of the account that asks (accountSignal). */
  account: AbortSignal;
}

/** How often a sync that failed is tried in all: over two minutes, or as
 * soon as the connection is back; the next event syncs anyway. */
const tries = 7;

let cursors = new WeakMap<QueryClient, string>();
let following = new WeakMap<QueryClient, Promise<void>>();
let waiting = new WeakMap<QueryClient, { named: Asked; run: Promise<void> }>();

// The next account follows its own positions, from the start.
onForgetAccount(() => {
  cursors = new WeakMap();
  following = new WeakMap();
  waiting = new WeakMap();
});

/** Follows the positions of the caller's conversations and followed
 * threads, refetching the entry or thread named too: one sync at a time
 * per query client; those asked before it starts join it, the next after
 * it. Without a list loaded, nothing is followed: a list loads whole when
 * it is shown. */
export function followPositions(
  queryClient: QueryClient,
  named: Named = { channel: '', thread: '' },
): Promise<void> {
  const joined = waiting.get(queryClient);
  const ids = joined?.named ?? {
    channels: new Set<string>(),
    threads: new Set<string>(),
    account: accountSignal(),
  };
  if (named.channel) ids.channels.add(named.channel);
  if (named.thread) ids.threads.add(named.thread);
  if (joined) return joined.run;
  const before = following.get(queryClient) ?? Promise.resolve();
  const run = before.then(() => {
    ids.account.throwIfAborted();
    waiting.delete(queryClient);
    // An entry that could not be read would stand wrong until its next event.
    return keepTrying(() => follow(queryClient, ids), ids.account, tries);
  });
  waiting.set(queryClient, { named: ids, run });
  following.set(
    queryClient,
    run.catch(() => undefined),
  );
  return run;
}

async function follow(queryClient: QueryClient, asked: Asked) {
  const { account } = asked;
  const conversations = queryClient.getQueryData(chatKeys.mine) !== undefined;
  const threads = threadsShown(queryClient);
  if (!conversations && !threads) return;
  const cursor = cursors.get(queryClient);
  const { data, error, response } = await api.GET('/sync', {
    params: { query: cursor ? { cursor } : {} },
    signal: account,
  });
  if (error) fail(error, response);
  account.throwIfAborted();
  const hadCursor = cursor !== undefined;
  if (threads) await followThreads(queryClient, data, asked);
  account.throwIfAborted();
  if (conversations) await followConversations(queryClient, data, hadCursor, asked);
  account.throwIfAborted();
  // Only once what moved is in: a try after a failure asks for it again.
  cursors.set(queryClient, data.cursor);
}

/** Refetches the followed threads that moved, or the lists whole. */
async function followThreads(queryClient: QueryClient, data: Sync, asked: Asked) {
  if (threadsAnew(data)) {
    await queryClient.invalidateQueries({ queryKey: chatKeys.threads }, { throwOnError: true });
    return;
  }
  const roots = [...new Set([...asked.threads, ...movedThreads(heldThreads(queryClient), data)])];
  for (let i = 0; i < roots.length; i += 100)
    await refreshThreads(queryClient, roots.slice(i, i + 100), asked.account);
}

/** Refetches the entries of the conversations that moved, or the list
 * whole. */
async function followConversations(
  queryClient: QueryClient,
  data: Sync,
  hadCursor: boolean,
  asked: Asked,
) {
  const list = queryClient.getQueryData<Channel[]>(chatKeys.mine);
  // A cursor that could not be continued, or a change of the list itself:
  // the list loads whole. The first sync has no cursor; its heads say
  // what moved since the list loaded.
  if (!list || (data.reset && hadCursor) || data.changes.some(wholeList)) {
    await queryClient.invalidateQueries(
      { queryKey: chatKeys.mine, exact: true },
      { throwOnError: true },
    );
    return;
  }
  if (metaMoved(list, data))
    for (const queryKey of shownElsewhere) void queryClient.invalidateQueries({ queryKey });
  const { refetch, patch } = moved(list, data);
  if (patch.size > 0) patchEntries(queryClient, patch);
  const ids = [...new Set([...asked.channels, ...refetch])];
  for (let i = 0; i < ids.length; i += 100)
    await refreshEntries(queryClient, ids.slice(i, i + 100), asked.account);
}

/** A change that names no conversation: the list itself changed. */
const wholeList = (c: Sync['changes'][number]) => c.kind === 'channels.changed' && !c.channelId;

type Head = Sync['channels'][number];

/** Whether what a mention of the whole channel and a change of the
 * conversation itself moved is the same in both heads. */
const sameEntry = (a: Head, b: Head) =>
  a.lastBroadcastSeq === b.lastBroadcastSeq && a.lastMetaSeq === b.lastMetaSeq;

/** What shows a conversation's name or messages beside the list and the
 * conversation itself. */
const shownElsewhere = [chatKeys.directory, chatKeys.saved, chatKeys.messagesByID];

/** Whether a conversation itself changed. A large one's event says only how
 * it stands at the end of its interval: a message right after the change
 * hides it there (advancedKeys), and only the sync still tells. */
function metaMoved(list: Channel[], { channels }: Sync): boolean {
  const was = new Map(list.map((c) => [c.id, c.head?.lastMetaSeq]));
  return channels.some((h) => h.lastMetaSeq > (was.get(h.channelId) ?? h.lastMetaSeq));
}

/** Whether two heads say the same of what a list shows. */
const sameAs = (a: Head, b: Head) =>
  sameEntry(a, b) && a.lastMsgSeq === b.lastMsgSeq && a.readSeq === b.readSeq;

/** What a head that moved asks of an entry. A head older than the
 * entry's (a sync read before a load of the whole list) asks nothing. A
 * channel that only got messages or was read keeps what its head says
 * as long as it stays unread or becomes read: the head's positions are
 * only the bound of what the server counts (messages of others, not
 * deleted), so an entry that would turn from read to unread refetches,
 * as the server may count nothing (the person's own message after a
 * deleted unread one). A direct conversation counts its unread messages,
 * a mention of the whole channel is counted, and a change of the name,
 * settings or members is not in the head: those entries refetch, as do
 * those the list lacks. */
function askedBy(had: Channel | undefined, h: Head): 'skip' | 'patch' | 'refetch' {
  const was = had?.head;
  if (!had || !was) return 'refetch';
  if (h.seq < was.seq || sameAs(was, h)) return 'skip';
  if (had.kind === 'direct' || !sameEntry(was, h)) return 'refetch';
  return h.lastMsgSeq > h.readSeq && had.unread !== true ? 'refetch' : 'patch';
}

/** What moved of the list: the entries to refetch, and those whose new
 * head alone says how they stand (patch, askedBy), besides those a personal
 * change names (a mention counted, a read that clears the counts). */
export function moved(
  list: Channel[],
  sync: Sync,
): { refetch: string[]; patch: Map<string, Head> } {
  const byId = new Map(list.map((c) => [c.id, c]));
  const refetch = new Set<string>();
  const patch = new Map<string, Head>();
  for (const h of sync.channels) {
    const what = askedBy(byId.get(h.channelId), h);
    if (what === 'patch') patch.set(h.channelId, h);
    else if (what === 'refetch') refetch.add(h.channelId);
  }
  for (const c of sync.changes)
    if (c.channelId && entryChanges.has(c.kind)) {
      refetch.add(c.channelId);
      patch.delete(c.channelId);
    }
  return { refetch: [...refetch], patch };
}

/** Puts the heads into their entries: read once the read position is at
 * the newest message, else as it was (askedBy), and active, as no longer
 * hidden, when a message came; never a head older than the entry's,
 * which a load of the whole list in between may have brought. The time of that activity is when this browser heard of
 * it, within a second of the post; the next refetch of the entry brings
 * the server's. */
function patchEntries(queryClient: QueryClient, heads: Map<string, Head>) {
  const now = new Date().toISOString();
  queryClient.setQueryData<Channel[]>(chatKeys.mine, (list) => list && patched(list, heads, now));
}

/** The list with the heads put into their entries (patchEntries). */
export function patched(list: Channel[], heads: Map<string, Head>, now: string): Channel[] {
  return list.map((c) => {
    const h = heads.get(c.id);
    if (!h || h.seq < (c.head?.seq ?? 0)) return c;
    const came = h.lastMsgSeq > (c.head?.lastMsgSeq ?? 0);
    return {
      ...c,
      head: h,
      unread: c.unread === true && h.lastMsgSeq > h.readSeq,
      ...(came && { lastActivityAt: now, hidden: false }),
    };
  });
}

/** Refetches the entries of ids and puts them into the list: a changed
 * one in its place, a new one at the end, one the caller left out. */
async function refreshEntries(queryClient: QueryClient, ids: string[], account: AbortSignal) {
  const marked = markedHere(queryClient);
  const { data, error, response } = await api.GET('/channels', {
    params: { query: { id: ids } },
    signal: account,
  });
  if (error) fail(error, response);
  const fresh = new Map(markedAsHere(data.items, await marked).map((c) => [c.id, c]));
  account.throwIfAborted();
  queryClient.setQueryData<Channel[]>(chatKeys.mine, (list) => {
    if (!list) return list;
    const kept = list.flatMap((c) => {
      if (!ids.includes(c.id)) return [c];
      const now = fresh.get(c.id);
      fresh.delete(c.id);
      return now ? [now] : [];
    });
    return [...kept, ...fresh.values()];
  });
}
