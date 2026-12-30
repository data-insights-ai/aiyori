// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { mockAttach } from '../../files/mocks/attachments';
import {
  acknowledgementsOf,
  following,
  followThread,
  postedPriority,
  reactionsOf,
} from './chatExtraState';
import { formView } from './formState';
import { sealedPollView } from './pollState';
import { mockChangesSince } from '../../../mocks/realtime';
import {
  mockAccounts,
  mockAllAccounts,
  mockIsGuest,
  mockKind,
} from '../../identity/mocks/identity';

type Channel = components['schemas']['Channel'];
type ChannelHead = components['schemas']['ChannelHead'];
type Message = components['schemas']['Message'];
type Version = components['schemas']['MessageVersion'];

// The chat mock's memory: what the handlers in chat.ts answer from and the
// demo in chatSeed.ts fills. The caller is always the identity mock's
// signed-in person.
export const state = {
  channels: [] as Channel[],
  members: new Map<string, Set<string>>(),
  /** Per channel, the linked groups each member came through (docs/explanation/user-groups.md). */
  memberGroups: new Map<string, Map<string, string[]>>(),
  messages: [] as Message[],
  versions: new Map<string, Version[]>(),
  /** The caller's saves by message: its own, as on the server. */
  saved: new Map<string, { id: string; savedAt: string }>(),
  /** The caller's read position per channel. */
  reads: new Map<string, string>(),
  /** When the caller last marked each channel read. */
  readAt: new Map<string, string>(),
  /** The conversations the caller closed, with the newest message then:
   * a newer one shows it again, as on the server. */
  hidden: new Map<string, string>(),
  next: 0,
};

const at = '2026-11-01T09:00:00Z';

/** Ids grow like UUIDv7, so id order is time order as on the server. */
export function id(): string {
  state.next += 1;
  return `0193a5d0-0000-7000-9000-${state.next.toString().padStart(12, '0')}`;
}

export function me(): string {
  return mockAccounts()[0]?.id ?? '';
}

/** As the server: members read their channels, everyone but a guest the
 * public ones (docs/explanation/guests.md). */
export function reads(c: Channel): boolean {
  return !!state.members.get(c.id)?.has(me()) || (c.kind === 'public' && !mockIsGuest());
}

/** The people a guest shares a channel with, itself among them; undefined
 * for everyone else, who sees the whole directory. */
export function seenByGuest(): Set<string> | undefined {
  if (!mockIsGuest()) return undefined;
  const seen = new Set([me()]);
  for (const members of state.members.values())
    if (members.has(me())) for (const id of members) seen.add(id);
  return seen;
}

export function inChannel(m: Message): boolean {
  return m.threadRootId === undefined || m.alsoInChannel === true;
}

// The last time stamp() gave.
let lastStamp = '';

/**
 * The time of a read or of an answer closing, later than the one before:
 * the server's clock tells two such events apart (microseconds), and
 * which came first decides whether an answer is news. In unit tests the
 * clock advances in steps of 20 ms (test/setup.ts), so a read and a close
 * in one step would otherwise read as at once, and the answer as read.
 */
export function stamp(): string {
  const now = new Date().toISOString();
  lastStamp = now > lastStamp ? now : new Date(Date.parse(lastStamp) + 1).toISOString();
  return lastStamp;
}

/** Starts the stamps over with the mock's state. */
export function resetStamps() {
  lastStamp = '';
}

/** Whether a message is news to a reader at `read` who last marked the
 * place read at `readAt`: past the position, or an assistant's answer
 * that closed since, as the server counts it. */
export function isNews(m: Message, read: string, readAt: string | undefined): boolean {
  return m.id > read || (readAt !== undefined && (m.answer?.closedAt ?? '') > readAt);
}

/** A channel as the caller sees it: with their role, and unread messages
 * and mentions of them in their own list. */
export function viewChannel(c: Channel, withUnread = false): Channel {
  const rest = { ...c };
  delete rest.role;
  delete rest.unread;
  delete rest.unreadCount;
  delete rest.head;
  delete rest.lastReadId;
  delete rest.firstLook;
  delete rest.mentionCount;
  delete rest.broadcastCount;
  if (!state.members.get(c.id)?.has(me())) return rest;
  const read = state.reads.get(c.id) ?? '';
  const readAt = state.readAt.get(c.id);
  // System messages are no unread ones.
  const shown = state.messages.filter(
    (m) =>
      m.channelId === c.id &&
      isNews(m, read, readAt) &&
      m.authorId !== me() &&
      !m.deleted &&
      !m.system &&
      inChannel(m),
  );
  const unread = shown.length;
  // Among the unread ones, those that mention the reader, and the others
  // that mention the whole channel.
  const personal = (m: Message) => m.markdown.includes(`<@${me()}>`);
  const everyone = (m: Message) => ['<@channel>', '<@here>'].some((t) => m.markdown.includes(t));
  const mentions = shown.filter(personal).length;
  const broadcasts = shown.filter((m) => !personal(m) && everyone(m)).length;
  const closed = state.hidden.get(c.id);
  const hidden =
    closed !== undefined && !state.messages.some((m) => m.channelId === c.id && m.id > closed);
  return {
    ...rest,
    role: c.createdBy === me() ? 'owner' : 'member',
    ...(deactivated(c) ? { deactivated: true } : {}),
    ...(withUnread && hidden ? { hidden: true } : {}),
    ...(withUnread
      ? {
          unread: unread > 0,
          ...(c.kind === 'direct' ? { unreadCount: Math.min(unread, 100) } : {}),
          head: headOf(c.id, unread > 0),
          mentionCount: Math.min(mentions, 100),
          broadcastCount: Math.min(broadcasts, 100),
        }
      : {
          ...(read ? { lastReadId: read } : {}),
          ...(state.reads.has(c.id) || readAt ? {} : { firstLook: true }),
        }),
  };
}

/** A message with its thread, reactions, acknowledgements and the caller's
 * save and follow, as the server sums them up. */
export function viewMessage(m: Message): Message {
  const replies = state.messages.filter((r) => r.threadRootId === m.id && !r.deleted);
  const last = replies.at(-1);
  const reactions = m.deleted ? [] : reactionsOf(m.id, me());
  const view: Message = {
    ...m,
    replyCount: replies.length,
    reactions,
    saved: state.saved.has(m.id),
  };
  if (m.threadRootId === undefined) view.following = following(m.id, m.authorId, me());
  if (m.priority?.requestAck && !m.deleted) view.acknowledgements = acknowledgementsOf(m.id);
  const form = m.deleted
    ? undefined
    : formView(m.id, me(), state.members.get(m.channelId)?.has(me()) === true);
  if (form) view.interaction = form;
  const poll = m.deleted
    ? undefined
    : sealedPollView(m.id, me(), state.members.get(m.channelId)?.has(me()) === true);
  if (poll) view.sealedPoll = poll;
  delete view.lastReplyAt;
  return last ? { ...view, lastReplyAt: last.createdAt } : view;
}

export function addChannel(
  name: string,
  createdBy: string,
  members: string[],
  extra: Partial<Channel> = {},
): Channel {
  const c: Channel = {
    id: id(),
    kind: 'public',
    name,
    topic: '',
    description: '',
    isDefault: false,
    encrypted: false,
    agentMode: 'mention',
    postingMode: 'everyone',
    readerReactions: true,
    readerReplies: true,
    linkPreviews: true,
    createdBy,
    createdAt: at,
    archived: false,
    ...extra,
  };
  state.channels.push(c);
  state.members.set(c.id, new Set(members));
  return c;
}

export function addDirect(people: string[]): Channel {
  const sorted = [...new Set(people)].sort();
  const c: Channel = {
    id: id(),
    kind: 'direct',
    topic: '',
    description: '',
    isDefault: false,
    directMembers: sorted,
    encrypted: false,
    agentMode: 'mention',
    postingMode: 'everyone',
    readerReactions: true,
    readerReplies: true,
    linkPreviews: true,
    createdBy: me(),
    createdAt: at,
    archived: false,
  };
  state.channels.push(c);
  state.members.set(c.id, new Set(sorted));
  return c;
}

export function addMessage(
  channelId: string,
  authorId: string,
  markdown: string,
  options: {
    /** A sealed message's: the id its browser chose and its ciphertext. */
    id?: string;
    ciphertext?: string;
    createdAt?: string;
    threadRootId?: string;
    alsoInChannel?: boolean;
    attachmentIds?: string[];
    quote?: components['schemas']['MessageQuote'];
    priority?: components['schemas']['MessagePriority'];
    command?: components['schemas']['MessageCommand'];
  } = {},
): Message {
  const { createdAt = new Date().toISOString(), threadRootId, alsoInChannel, quote } = options;
  const priority = postedPriority(options.priority);
  const m: Message = {
    id: options.id ?? id(),
    channelId,
    authorId,
    authorKind: mockKind(authorId),
    createdAt,
    deleted: false,
    markdown,
    replyCount: 0,
    attachments: [],
    reactions: [],
    saved: false,
    ...(threadRootId === undefined ? {} : { threadRootId, alsoInChannel: alsoInChannel ?? false }),
    ...(quote ? { quote } : {}),
    ...(options.command ? { command: options.command } : {}),
    ...(priority ? { priority } : {}),
    ...(options.ciphertext === undefined ? {} : { ciphertext: options.ciphertext }),
  };
  m.attachments = mockAttach(options.attachmentIds ?? [], channelId, m.id);
  state.messages.push(m);
  if (threadRootId !== undefined) follow(threadRootId, m);
  // A message of files only has no version, as on the server.
  if (markdown !== '') state.versions.set(m.id, [{ version: 1, markdown, createdAt }]);
  return m;
}

/** Whether the caller may mention the whole channel, as the server's
 * default rule decides: its owners and admins, its members while it has at
 * most 20 of them. */
export function mayNotifyAll(c: Channel): boolean {
  const members = state.members.get(c.id);
  if (!members?.has(me())) return false;
  return c.createdBy === me() || mockAccounts()[0]?.role === 'admin' || members.size <= 20;
}

/** Replying makes the caller follow a thread, read up to their reply, and
 * so does a reply that mentions them, also after an unfollow; a reply to
 * the caller's own message only while they did not unfollow it. */
function follow(rootId: string, reply: Message) {
  const root = state.messages.find((x) => x.id === rootId);
  if (reply.authorId === me()) followThread(rootId, reply.id);
  else if (reply.markdown.includes(`<@${me()}>`)) followThread(rootId);
  else if (root?.authorId === me()) followThread(rootId, '', false);
}

/** A direct conversation whose every other member is disabled, which
 * takes nothing new, as on the server. */
export function deactivated(c: Channel): boolean {
  const others = (c.directMembers ?? []).filter((id) => id !== me());
  if (c.kind !== 'direct' || others.length === 0) return false;
  const accounts = mockAllAccounts();
  return others.every((id) => accounts.find((u) => u.id === id)?.disabled !== false);
}

/** The newest message of a channel, '' before the first. */
export function newestIn(channelId: string): string {
  return state.messages.filter((m) => m.channelId === channelId).at(-1)?.id ?? '';
}

const news = ['message.posted', 'answer.updated', 'messages.imported'];
const meta = ['channel.updated', 'channel.private', 'member.added', 'member.removed'];

function lastOf(items: { seq: number; kind: string }[], kinds: string[]) {
  return items.findLast((c) => kinds.includes(c.kind))?.seq ?? 0;
}

/** A conversation's positions as the server keeps them, from the mock's
 * realtime log, and the reader's: read to the end when nothing is unread,
 * else to before the newest message. */
export function headOf(channelId: string, unread: boolean): ChannelHead {
  const { items } = mockChangesSince(channelId, 0);
  const lastMsgSeq = lastOf(items, news);
  return {
    channelId,
    seq: items.length,
    lastMsgSeq,
    lastBroadcastSeq: 0,
    lastMetaSeq: lastOf(items, meta),
    readSeq: unread ? Math.max(lastMsgSeq - 1, 0) : items.length,
  };
}

/** A thread's position as the server keeps it on its first message: the
 * position its newest reply or answer took, 0 before the first. */
export function threadSeqOf(channelId: string, rootId: string): number {
  const { items } = mockChangesSince(channelId, 0);
  return items.findLast((c) => c.threadRootId === rootId && news.includes(c.kind))?.seq ?? 0;
}
