// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { id, inChannel, me, state as chat, viewChannel } from '../../chat/mocks/chatState';
import { mockRealtime } from '../../../mocks/realtime';
import { extraState } from '../../chat/mocks/chatExtraState';
import { mockKind } from '../../identity/mocks/identity';

type Notification = components['schemas']['Notification'];
type Settings = components['schemas']['NotificationSettings'];
type Source = components['schemas']['NotificationSource'];
type Conversation = components['schemas']['InboxConversation'];
type PushSubscription = components['schemas']['PushSubscription'];

// The notify mock's memory: the caller's settings and notifications, and
// who else does not want to be disturbed. chatSeed.ts fills it.
export const notifyState = {
  settings: defaults(),
  dndUntil: undefined as string | undefined,
  notifications: [] as Notification[],
  /** Others with do not disturb on. */
  away: new Set<string>(),
  subscriptions: [] as PushSubscription[],
  /** When the caller sent test pushes, newest last. */
  testPushes: [] as number[],
  /** The token of the last confirmation mail of the digest. */
  digestToken: undefined as string | undefined,
};

function defaults(): Settings {
  return {
    level: 'mentions',
    sound: true,
    keywords: [],
    timeZone: 'Europe/Vienna',
    schedule: { enabled: false, days: [] },
    doNotDisturb: { active: false },
    appearOffline: false,
    push: false,
    pushDelay: 'twoMinutes',
    digest: { enabled: false, confirmed: false },
    channels: [],
    reactions: 'activity',
    assistantReactions: false,
  };
}

export function resetNotifyState() {
  Object.assign(notifyState, {
    settings: defaults(),
    dndUntil: undefined,
    notifications: [],
    away: new Set<string>(),
    subscriptions: [],
    testPushes: [],
    digestToken: undefined,
  });
}

function dndActive(): boolean {
  return notifyState.dndUntil !== undefined && notifyState.dndUntil > new Date().toISOString();
}

/** The settings with do not disturb as of now; the mock knows no schedule. */
export function viewSettings(): Settings {
  const until = dndActive() ? notifyState.dndUntil : undefined;
  return {
    ...notifyState.settings,
    doNotDisturb: until
      ? { active: true, reason: 'manual', until, changesAt: until }
      : { active: false },
  };
}

/** Stores a notification for the caller and tells their topic, as notify
 * does when a producer asks. */
export function notifyMe(
  source: Source,
  fields: Omit<Notification, 'id' | 'source' | 'createdAt'>,
  createdAt = new Date().toISOString(),
): Notification {
  const override = notifyState.settings.channels.find((c) => c.channelId === fields.channelId);
  const level = override?.level ?? notifyState.settings.level;
  // Neither mute nor the level holds back a reminder the person asked for.
  const asked = source === 'reminder';
  const silencedBy =
    !asked && override?.muted
      ? 'muted'
      : !asked && level === 'nothing'
        ? 'level'
        : dndActive()
          ? 'doNotDisturb'
          : undefined;
  const n: Notification = {
    id: id(),
    source,
    createdAt,
    ...fields,
    ...(silencedBy ? { silencedBy } : {}),
  };
  notifyState.notifications.push(n);
  mockRealtime.emit(`user:${me()}`, { type: 'notification.created', notificationId: n.id });
  return n;
}

/** A direct message or a thread reply tells the caller without a stored
 * notification, as notify does (message.alerted); chat's unread state
 * stands for it. */
export function alertMe(where: { channelId: string; messageId: string; threadRootId?: string }) {
  mockRealtime.emit(`user:${me()}`, { type: 'message.alerted', userId: me(), ...where });
}

/** A settled request's notification is read, as notify.Gone does. */
export function gone(notificationId: string) {
  const n = notifyState.notifications.find((x) => x.id === notificationId && !x.readAt);
  if (!n) return;
  n.readAt = new Date().toISOString();
  mockRealtime.emit(`user:${me()}`, { type: 'notifications.read' });
}

/** Reading a conversation reads its notifications about messages shown
 * there, but for an answer that waits for the person and the reactions to
 * the caller's messages. */
export function seen(channelId: string, upTo: string, threadRootId?: string) {
  const now = new Date().toISOString();
  let read = false;
  for (const n of notifyState.notifications) {
    const shown = threadRootId
      ? n.threadRootId === threadRootId
      : n.channelId === channelId && !n.threadRootId;
    if (
      shown &&
      !n.readAt &&
      n.source !== 'reaction' &&
      n.answer !== 'waiting' &&
      (n.messageId ?? '') <= upTo
    ) {
      n.readAt = now;
      read = true;
    }
  }
  if (read) mockRealtime.emit(`user:${me()}`, { type: 'notifications.read' });
}

const newest = (a: Conversation, b: Conversation) => b.lastMessageAt.localeCompare(a.lastMessageAt);

/** The caller's unread conversations, newest first, without muted ones. */
export function unreadConversations(direct: boolean): Conversation[] {
  const muted = new Set(
    notifyState.settings.channels.filter((c) => c.muted).map((c) => c.channelId),
  );
  return chat.channels
    .filter(
      (c) =>
        chat.members.get(c.id)?.has(me()) && (c.kind === 'direct') === direct && !muted.has(c.id),
    )
    .map((c) => ({ channel: c, view: viewChannel(c, true) }))
    .filter(({ view }) => view.unread === true)
    .map(({ channel, view }) => ({
      channelId: channel.id,
      ...(view.unreadCount === undefined ? {} : { unreadCount: view.unreadCount }),
      lastMessageAt:
        chat.messages.filter((m) => m.channelId === channel.id && inChannel(m)).at(-1)?.createdAt ??
        channel.createdAt,
    }))
    .sort(newest);
}

/** As the server: where the caller ignores mentions of everyone, their
 * channel list counts none (ignoreBroadcasts). */
export function withIgnored(c: components['schemas']['Channel']) {
  const ignored = notifyState.settings.channels.some(
    (o) => o.channelId === c.id && o.ignoreBroadcasts,
  );
  return ignored && c.broadcastCount !== undefined ? { ...c, broadcastCount: 0 } : c;
}

/** A workflow of the caller's paused because they can no longer reach its
 * channel: notify sends that notice without a channel, so it names none. */
export function notifyWorkflowPaused(createdAt: string): Notification {
  return notifyMe('workflowPaused', { subject: { kind: 'workflow', id: id() } }, createdAt);
}

/** The reactions an entry about the caller's message shows, as notify
 * counts them: not the caller's own, an assistant's only when chosen;
 * undefined when none is left. */
export function reactionsShown(messageId: string): Notification['reactions'] {
  const counted = (extraState.reactions.get(messageId) ?? []).filter(
    (r) =>
      r.userId !== me() &&
      (notifyState.settings.assistantReactions || mockKind(r.userId) !== 'assistant'),
  );
  if (counted.length === 0) return undefined;
  const people = [...new Set(counted.map((r) => r.userId).reverse())];
  return {
    emoji: [...new Set(counted.map((r) => r.emoji))],
    userIds: people.slice(0, 10),
    people: people.length,
  };
}

/** Off, or a muted conversation, ends the caller's entries about
 * reactions there, as the server does. */
export function endReactionEntries(channelId?: string) {
  notifyState.notifications = notifyState.notifications.filter(
    (n) => n.source !== 'reaction' || (channelId !== undefined && n.channelId !== channelId),
  );
}

/** Someone else reacted to the caller's message: notify's one entry about
 * it, new or unread again with the latest reactor, as the server keeps it;
 * nothing while reactions are off or the conversation is muted. */
export function reactedToMine(
  where: { channelId: string; messageId: string; threadRootId?: string },
  actorId: string,
) {
  const muted = notifyState.settings.channels.some(
    (c) => c.channelId === where.channelId && c.muted,
  );
  if (notifyState.settings.reactions === 'off' || muted) return;
  const before = notifyState.notifications.find(
    (n) => n.source === 'reaction' && n.messageId === where.messageId,
  );
  notifyState.notifications = notifyState.notifications.filter((n) => n !== before);
  const n: Notification = {
    // A new id, as the server orders the entry by when it became news.
    id: id(),
    source: 'reaction',
    createdAt: new Date().toISOString(),
    ...where,
    actorId,
    ...(dndActive() ? { silencedBy: 'doNotDisturb' as const } : {}),
  };
  notifyState.notifications.push(n);
  mockRealtime.emit(`user:${me()}`, { type: 'notification.created', notificationId: n.id });
}
