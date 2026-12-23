// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { assistantAccounts } from '../../assistant/mocks/assistants';
import { state as chat, me, viewMessage } from './chatState';
import { emitMessage } from './fromBob';
import { http } from '../../../mocks/http';
import { mockAccounts } from '../../identity/mocks/identity';
import { mockRealtime } from '../../../mocks/realtime';
import { connectionTopic } from '../../../realtime/contract';
import { notifyState, viewSettings } from '../../notify/mocks/notifyState';
import { problem } from '../../../mocks/problem';
import { pageInOrder } from '../../../mocks/keyset';

type UserStatus = components['schemas']['UserStatus'];
type PresenceState = components['schemas']['PresenceState'];
type Person = components['schemas']['Presence'];

// Statuses, pins, saves, presence and typing for `pnpm dev:mock` and the
// tests, beside the chat mock's memory (chatState.ts).
export const organizing = {
  statuses: new Map<string, UserStatus>(),
  pins: new Map<string, { channelId: string; pinnedBy: string; pinnedAt: string }>(),
  presence: new Map<string, PresenceState>(),
  /** Whom the page's connection watches (watchPresence). */
  watched: new Set<string>(),
  /** In the browser demo, someone answers a typing person by typing too. */
  echoTyping: false,
  /** Counts saves, so the newest save sorts first by id, as on the server. */
  saves: 0,
  /** When the reader last changed their status: one change per 5 s. */
  statusChangedAt: -Infinity,
};

const statusEvery = 5000;

/** Takes a status change, or says it comes too soon, as the server does. */
function statusAllowed() {
  if (Date.now() - organizing.statusChangedAt < statusEvery) return false;
  organizing.statusChangedAt = Date.now();
  return true;
}

/** Someone else starts typing, as the server would tell it. */
export function mockTypingFrom(userId: string, channelId: string, threadRootId?: string) {
  mockRealtime.emit(`channel:${channelId}`, {
    type: 'typing.started',
    channelId,
    userId,
    ...(threadRootId ? { threadRootId } : {}),
  });
}

/** The demo: Bob is on holiday and online, Carla focuses and is away,
 * Devika is offline; #engineering has its release thread pinned. */
export function seedOrganizing() {
  organizing.statuses.clear();
  organizing.pins.clear();
  chat.saved.clear();
  organizing.presence.clear();
  organizing.watched = new Set();
  organizing.echoTyping = false;
  organizing.saves = 0;
  organizing.statusChangedAt = -Infinity;
  const [ada, bob, carla, devika] = mockAccounts();
  if (!ada || !bob || !carla || !devika) return;
  organizing.statuses.set(bob.id, { userId: bob.id, emoji: '🏖️', text: 'On holiday' });
  organizing.statuses.set(carla.id, {
    userId: carla.id,
    emoji: '🎧',
    text: 'Focusing',
    until: new Date(Date.now() + 4 * 60 * 60_000).toISOString(),
  });
  for (const [person, presence] of [
    [ada, 'online'],
    [bob, 'online'],
    [carla, 'away'],
    [devika, 'offline'],
  ] as const)
    organizing.presence.set(person.id, presence);
  const release = chat.messages.find((m) => m.markdown.startsWith('Release'));
  if (release)
    organizing.pins.set(release.id, {
      channelId: release.channelId,
      pinnedBy: bob.id,
      pinnedAt: release.createdAt,
    });
}

const findMessage = (messageId: string) => chat.messages.find((m) => m.id === messageId);
const isMember = (channelId: string) => chat.members.get(channelId)?.has(me()) ?? false;

const statusHandlers = [
  http.put('/me/status', async ({ request, response }) => {
    const body = await request.json();
    if (body.emoji.trim() === '' && body.text.trim() === '')
      return response('default').json(problem(422), { status: 422 });
    if (!statusAllowed()) return response(429).json(problem(429));
    const status: UserStatus = {
      userId: me(),
      emoji: body.emoji.trim(),
      text: body.text.trim(),
      ...(body.until ? { until: body.until } : {}),
    };
    organizing.statuses.set(me(), status);
    mockStateChanged(me());
    return response(200).json(status);
  }),
  http.delete('/me/status', ({ response }) => {
    if (!statusAllowed()) return response(429).json(problem(429));
    organizing.statuses.delete(me());
    mockStateChanged(me());
    return response(204).empty();
  }),
];

const pinHandlers = [
  http.get('/channels/{channelId}/pins', ({ params, response }) =>
    response(200).json({
      items: [...organizing.pins.entries()]
        .filter(
          ([messageId, p]) => p.channelId === params.channelId && !findMessage(messageId)?.deleted,
        )
        .sort(([, a], [, b]) => b.pinnedAt.localeCompare(a.pinnedAt))
        .flatMap(([messageId, p]) => {
          const m = findMessage(messageId);
          return m ? [{ message: viewMessage(m), pinnedBy: p.pinnedBy, pinnedAt: p.pinnedAt }] : [];
        }),
    }),
  ),
  http.put('/messages/{messageId}/pin', ({ params, response }) => {
    const m = findMessage(params.messageId);
    if (!m || !isMember(m.channelId))
      return response('default').json(problem(403), { status: 403 });
    if (!organizing.pins.has(m.id)) {
      organizing.pins.set(m.id, {
        channelId: m.channelId,
        pinnedBy: me(),
        pinnedAt: new Date().toISOString(),
      });
      emitMessage('message.pinned', m);
    }
    return response(204).empty();
  }),
  http.delete('/messages/{messageId}/pin', ({ params, response }) => {
    const m = findMessage(params.messageId);
    if (organizing.pins.delete(params.messageId) && m) emitMessage('message.unpinned', m);
    return response(204).empty();
  }),
];

/** A save is the caller's own: only their other pages hear of it. */
function savedChanged(type: string, messageId: string) {
  const channelId = findMessage(messageId)?.channelId;
  mockRealtime.emit(`user:${me()}`, { type, messageId, ...(channelId ? { channelId } : {}) });
}

const savedHandlers = [
  http.get('/saved-messages', ({ query, response }) => {
    const saves = [...chat.saved.entries()]
      .sort(([, a], [, b]) => b.id.localeCompare(a.id))
      .flatMap(([messageId, s]) => {
        const m = findMessage(messageId);
        return m && !m.deleted ? [{ id: s.id, savedAt: s.savedAt, message: viewMessage(m) }] : [];
      });
    return response(200).json(pageInOrder(saves, (save) => save.id, query));
  }),
  http.put('/saved-messages/{messageId}', ({ params, response }) => {
    if (!findMessage(params.messageId))
      return response('default').json(problem(404), { status: 404 });
    if (!chat.saved.has(params.messageId)) {
      organizing.saves += 1;
      savedChanged('message.saved', params.messageId);
      chat.saved.set(params.messageId, {
        id: `0193a5d0-0000-7000-a000-${organizing.saves.toString().padStart(12, '0')}`,
        savedAt: new Date().toISOString(),
      });
    }
    return response(204).empty();
  }),
  http.delete('/saved-messages/{messageId}', ({ params, response }) => {
    if (chat.saved.delete(params.messageId)) savedChanged('message.unsaved', params.messageId);
    return response(204).empty();
  }),
];

/** The people who share a conversation with the caller, the caller
 * included: whose presence the caller sees. */
function sharing(): Set<string> {
  const out = new Set([me()]);
  for (const people of chat.members.values())
    if (people.has(me())) for (const p of people) out.add(p);
  return out;
}

/** What the caller may see of a person, as the server answers it:
 * presence where they share a conversation (assistants have none), a
 * status that has not ended, do not disturb. */
function personOf(userId: string): Person {
  const status = organizing.statuses.get(userId);
  const assistant = assistantAccounts().some((a) => a.id === userId);
  return {
    userId,
    ...(sharing().has(userId) &&
      !assistant && { state: organizing.presence.get(userId) ?? 'offline' }),
    ...(status && (!status.until || Date.parse(status.until) > Date.now()) && { status }),
    doNotDisturb:
      userId === me() ? viewSettings().doNotDisturb.active : notifyState.away.has(userId),
  };
}

/** Someone's presence, status or do not disturb changed: the connection
 * hears their whole state when it watches them, as from the server. */
export function mockStateChanged(userId: string) {
  if (!organizing.watched.has(userId)) return;
  mockRealtime.emit(connectionTopic, { type: 'presence.states', states: [personOf(userId)] });
}

const liveHandlers = [
  http.get('/presence', ({ query, response }) =>
    response(200).json({ items: query.getAll('userIds').map(personOf) }),
  ),
  http.put('/presence/watched', async ({ request, response }) => {
    const body = await request.json();
    if (body.userIds.length > 200) return response('default').json(problem(400), { status: 400 });
    organizing.watched = new Set(body.userIds);
    return response(200).json({ items: body.userIds.map(personOf) });
  }),
  http.post('/presence/activity', ({ response }) => response(204).empty()),
  http.post('/channels/{channelId}/typing', async ({ params, request, response }) => {
    if (!isMember(params.channelId)) return response('default').json(problem(403), { status: 403 });
    const body = await request.json();
    const bob = mockAccounts()[1];
    if (organizing.echoTyping && bob)
      setTimeout(() => {
        mockTypingFrom(bob.id, params.channelId, body.threadRootId);
      }, 800);
    return response(204).empty();
  }),
];

export const organizingHandlers = [
  ...statusHandlers,
  ...pinHandlers,
  ...savedHandlers,
  ...liveHandlers,
];
