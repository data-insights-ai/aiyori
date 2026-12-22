// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { me } from '../../chat/mocks/chatState';
import { unreadFollowedThreads } from '../../chat/mocks/threads';
import { mockStateChanged } from '../../chat/mocks/organizing';
import { http } from '../../../mocks/http';
import { mockRealtime } from '../../../mocks/realtime';
import {
  endReactionEntries,
  notifyState,
  reactionsShown,
  unreadConversations,
  viewSettings,
} from './notifyState';
import { problem } from '../../../mocks/problem';
import { mockAccounts } from '../../identity/mocks/identity';
import { pageInOrder } from '../../../mocks/keyset';

type InboxThread = components['schemas']['InboxThread'];

// The notify mock: notifications, the inbox, settings, do not disturb and
// availability, answered from notifyState.ts.

/** As the server: an entry about reactions shows them as they count now,
 * and goes with the last. */
const newestFirst = () =>
  [...notifyState.notifications].reverse().flatMap((n) => {
    if (n.source !== 'reaction') return [n];
    const reactions = reactionsShown(n.messageId ?? '');
    return reactions ? [{ ...n, reactions }] : [];
  });
const unread = () => newestFirst().filter((n) => !n.readAt);

/** As the server: the followed threads with unread replies, newest first. */
function threadsOf(): InboxThread[] {
  return unreadFollowedThreads().map((f) => ({
    channelId: f.root.channelId,
    threadRootId: f.root.id,
    unreadReplies: f.unreadCount,
    lastReplyAt: f.root.lastReplyAt ?? f.root.createdAt,
  }));
}

function changed() {
  mockRealtime.emit(`user:${me()}`, { type: 'notification-settings.changed' });
  mockStateChanged(me());
}

/** Someone else turns do not disturb on or off; tests and the demo call it. */
export function mockAway(userId: string, away: boolean) {
  if (away) notifyState.away.add(userId);
  else notifyState.away.delete(userId);
  mockStateChanged(userId);
}

const listHandlers = [
  http.get('/notifications', ({ query, response }) => {
    const items = query.get('unread') === 'true' ? unread() : newestFirst();
    return response(200).json({
      ...pageInOrder(items, (n) => n.id, query),
      unreadCount: Math.min(unread().filter((n) => n.source !== 'reaction').length, 100),
    });
  }),
  http.post('/notifications/{notificationId}/read', ({ params, response }) => {
    const n = notifyState.notifications.find((x) => x.id === params.notificationId);
    if (!n) return response('default').json(problem(404), { status: 404 });
    n.readAt ??= new Date().toISOString();
    return response(204).empty();
  }),
  http.post('/notifications/read', async ({ request, response }) => {
    const body = await request.json();
    const now = new Date().toISOString();
    // As the server: a conversation or thread leaves its reactions, which
    // are marked by their ids.
    const scoped = Boolean(body.channelId || body.threadRootId);
    for (const n of notifyState.notifications)
      if (
        (!body.channelId || n.channelId === body.channelId) &&
        (!body.threadRootId || n.threadRootId === body.threadRootId) &&
        !(scoped && n.source === 'reaction')
      )
        n.readAt ??= now;
    return response(204).empty();
  }),
  http.get('/inbox', ({ response }) => {
    // As the server: the newest 200 unread notifications (inboxDepth).
    const items = unread().slice(0, 200);
    return response(200).json({
      channels: unreadConversations(false),
      directMessages: unreadConversations(true),
      mentions: items.filter((n) => n.source === 'mention' || n.source === 'keyword'),
      threads: threadsOf(),
      notifications: items.filter(
        (n) => n.source !== 'mention' && n.source !== 'keyword' && n.source !== 'reaction',
      ),
      reactions: items.filter((n) => n.source === 'reaction'),
    });
  }),
];

const settingsHandlers = [
  http.get('/me/notification-settings', ({ response }) => response(200).json(viewSettings())),
  http.put('/me/notification-settings', async ({ request, response }) => {
    const body = await request.json();
    const keywords = [...new Set(body.keywords.map((k) => k.trim().toLowerCase()).filter(Boolean))];
    // A replacement: an absent push level follows the level, an absent sound is on.
    delete notifyState.settings.pushLevel;
    Object.assign(notifyState.settings, {
      ...body,
      keywords,
      sound: body.sound ?? true,
      reactions: body.reactions ?? notifyState.settings.reactions,
      agentReactions: body.agentReactions ?? notifyState.settings.agentReactions,
    });
    if (notifyState.settings.reactions === 'off') endReactionEntries();
    changed();
    return response(200).json(viewSettings());
  }),
  http.put('/me/do-not-disturb', async ({ request, response }) => {
    const body = await request.json();
    notifyState.dndUntil =
      body.until ?? new Date(Date.now() + (body.minutes ?? 0) * 60_000).toISOString();
    changed();
    return response(200).json(viewSettings());
  }),
  http.delete('/me/do-not-disturb', ({ response }) => {
    notifyState.dndUntil = undefined;
    changed();
    return response(200).json(viewSettings());
  }),
  http.put('/me/appear-offline', ({ response }) => {
    notifyState.settings.appearOffline = true;
    changed();
    return response(200).json(viewSettings());
  }),
  http.delete('/me/appear-offline', ({ response }) => {
    notifyState.settings.appearOffline = false;
    changed();
    return response(200).json(viewSettings());
  }),
  http.put('/channels/{channelId}/notification-settings', async ({ params, request, response }) => {
    const body = await request.json();
    const saved = {
      channelId: params.channelId,
      muted: body.muted,
      ignoreBroadcasts: body.ignoreBroadcasts ?? false,
      ...(body.level ? { level: body.level } : {}),
      ...(body.pushLevel ? { pushLevel: body.pushLevel } : {}),
    };
    const others = notifyState.settings.channels.filter((c) => c.channelId !== params.channelId);
    const any = body.level ?? body.pushLevel ?? (body.muted || saved.ignoreBroadcasts);
    notifyState.settings.channels = any ? [...others, saved] : others;
    if (body.muted) endReactionEntries(params.channelId);
    changed();
    return response(200).json(saved);
  }),
  http.get('/availability', ({ query, response }) => {
    // A guest learns nobody's do not disturb.
    const guest = mockAccounts()[0]?.role === 'guest';
    const items = query.getAll('userIds').map((userId) => ({
      userId,
      doNotDisturb:
        !guest &&
        (userId === me() ? viewSettings().doNotDisturb.active : notifyState.away.has(userId)),
    }));
    return response(200).json({ items });
  }),
];

export const notifyHandlers = [...listHandlers, ...settingsHandlers];
