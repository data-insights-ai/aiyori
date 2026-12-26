// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { answerMentions, askAgain, dropObserver } from '../../assistant/mocks/answers';
import type { components } from '../../../api/schema.gen';
import { mockAttach, resetAttachmentsMock } from '../../files/mocks/attachments';
import { http } from '../../../mocks/http';
import { resetIntegrationAccounts } from '../../integrations/mocks/integrationAccounts';
import { resetIntegrations } from '../../integrations/mocks/integrationState';
import { resetMeetings } from '../../meetings/mocks/meetings';
import { mockOnGuestJoin } from '../../identity/mocks/identity';
import { mockRealtime } from '../../../mocks/realtime';
import { forgetMessage, resetMemoryMock } from '../../memory/mocks/memory';
import { resetNotifyState, seen, withIgnored } from '../../notify/mocks/notifyState';
import { resetExtraState } from './chatExtraState';
import { addForm, addPoll, pollRefusal, resetForms } from './formState';
import { addSealedPoll, resetSealedPolls } from './sealedPollState';
import { emitMessageEvent } from './reactions';
import { emitMessage, emitPosted } from './fromBob';
import { seedChat } from './chatSeed';
import { seedLargeChat } from './chatSeedLarge';
import { seededLarge } from '../../../mocks/scale';
import { seedChatExtras } from './chatSeedExtras';
import { seedOrganizing } from './organizing';
import {
  addChannel,
  addDirect,
  addMessage,
  deactivated,
  inChannel,
  mayNotifyAll,
  me,
  reads,
  resetStamps,
  stamp,
  state,
  viewChannel,
  viewMessage,
} from './chatState';
import { problem } from '../../../mocks/problem';
import * as sealed from './sealed';
import { channelName, mayPost, postingRefusal, resetPostingMock } from './channelSettings';
import { membershipLine } from './systemMessages';
import { changesQuote, postRefused, replyRefusal, textRefused } from './messageActions';
import { pageInOrder } from '../../../mocks/keyset';

// An in-memory chat for `pnpm dev:mock` and the tests, seeded with the demo
// in chatSeed.ts. Lists are newest first in one page, as the server's first;
// a channel's messages come in pages of `messagePage`, as the server's do.

let messagePage = 50;

/** Pages of n messages instead of the server's 50, so a test of paging
 * renders a few dozen messages, not hundreds; resetChatMock sets 50 again. */
export function setMockPageSize(n: number) {
  messagePage = n;
}

const notFound = { status: 404 as const };
const missing = problem(404);
type Message = components['schemas']['Message'];

/** The events of a member change, as the server sends them: to the
 * channel, and to the person, whose list of conversations changed. */
function membersChanged(type: string, channelId: string, userId: string) {
  mockRealtime.emit(`channel:${channelId}`, { type, channelId, userId });
  mockRealtime.emit(`user:${userId}`, { type: 'channels.changed', channelId });
}

/** Bob adds the signed-in person to a channel: it appears in their sidebar
 * through the realtime event, without a reload. */
export function mockAddedByBob(channelId: string) {
  state.members.get(channelId)?.add(me());
  membersChanged('member.added', channelId, me());
}

/** The caller's list of conversations changed, on their own topic. */
export function emitChannelsChanged(channelId: string) {
  mockRealtime.emit(`user:${me()}`, { type: 'channels.changed', channelId });
}

/** Starts the chat mock and its integrations over; tests call it. */
// A guest joins #design, the channel its mock invitation names.
mockOnGuestJoin((userId) => {
  const design = state.channels.find((c) => c.name === 'design');
  if (design) state.members.get(design.id)?.add(userId);
});

export function resetChatMock() {
  resetPostingMock();
  messagePage = 50;
  state.channels = [];
  state.members = new Map();
  state.memberGroups = new Map();
  state.messages = [];
  state.versions = new Map();
  state.reads = new Map();
  state.readAt = new Map();
  resetStamps();
  state.hidden = new Map();
  state.next = 0;
  resetNotifyState();
  resetAttachmentsMock();
  resetExtraState();
  resetForms();
  resetSealedPolls();
  resetIntegrationAccounts();
  seedChat();
  seedChatExtras();
  resetIntegrations();
  resetMeetings();
  seedOrganizing();
  if (seededLarge) seedLargeChat();
  // The record's seed names chat's messages, so it starts over with them.
  resetMemoryMock();
}
resetChatMock();

const find = (channelId: string) => state.channels.find((c) => c.id === channelId);
const findMessage = (messageId: string) => state.messages.find((m) => m.id === messageId);
const newestFirst = <T>(items: T[]) => [...items].reverse();

const nilId = '00000000-0000-0000-0000-000000000000';

/** items[start, end) of a list newest first, with cursors both ways. */
function stretch(items: Message[], start: number, end: number) {
  const page = items.slice(start, end);
  const [first, last] = [page[0], page.at(-1)];
  return {
    items: page,
    ...(start > 0 && first ? { prevCursor: first.id } : {}),
    ...(end < items.length && last ? { nextCursor: last.id } : {}),
  };
}

/** The page around a message (half the rest each way, more of one where
 * the other has fewer) or after a prevCursor, as the server pages;
 * undefined for a message not in the list. */
function windowOf(items: Message[], at: { around: string | null; after: string | null }) {
  // After the nil id, every message is newer: the oldest come first.
  const i =
    at.after === nilId ? items.length : items.findIndex((m) => m.id === (at.around ?? at.after));
  if (i < 0) return undefined;
  if (at.around === null) return stretch(items, Math.max(0, i - messagePage), i);
  const n = messagePage - 1;
  const newer = Math.min(i, Math.max(Math.floor(n / 2), n - (items.length - 1 - i)));
  return stretch(items, i - newer, i + 1 + Math.min(items.length - 1 - i, n - newer));
}

/** The page of a list, newest first, that cursor, after or around asks
 * for, as the server pages; undefined for around a message not in it. */
function listPage(
  stored: Message[],
  query: { get: (name: 'cursor' | 'after' | 'around' | 'limit') => string | null },
) {
  const listed = newestFirst(stored).map(viewMessage);
  const at = { around: query.get('around'), after: query.get('after') };
  if (at.around === null && at.after === null)
    return pageInOrder(listed, (m) => m.id, query, messagePage);
  return windowOf(listed, at);
}

/** Why the server refuses a post, as its status; undefined when it posts:
 * no member, a direct conversation with a deactivated person, a
 * reader of an announcement channel (postingRefusal), a broadcast the
 * caller may not send, a thread root that is none, a
 * priority on a reply. */
function postRefusal(
  channelId: string,
  body: components['schemas']['NewMessage'],
): 400 | 403 | 409 | 422 | undefined {
  const c = find(channelId);
  if (!c || !state.members.get(channelId)?.has(me())) return 403;
  if (deactivated(c)) return 409;
  const posting = postingRefusal(
    c,
    body.threadRootId === undefined || body.alsoInChannel === true ? 'post' : 'reply',
  );
  if (posting) return posting;
  const refused = sealed.sealedRefusal(c, body);
  if (refused !== undefined) return refused;
  if (postRefused(body)) return 422;
  if (/<@(channel|here)>/.test(body.markdown) && !mayNotifyAll(c)) return 403;
  return body.threadRootId === undefined ? undefined : replyRefusal(body.threadRootId, body);
}

const channelHandlers = [
  http.get('/channels', ({ request, response }) => {
    const query = new URL(request.url).searchParams;
    const reader = query.get('readableBy');
    // By id, those named: a client refetches the entries that moved.
    const named = query.has('id') ? query.getAll('id') : undefined;
    const mine = state.channels
      .filter((c) => state.members.get(c.id)?.has(me()))
      .filter((c) => !named || named.includes(c.id))
      .filter((c) => !reader || c.kind === 'public' || state.members.get(c.id)?.has(reader));
    const page = named ? { items: mine } : pageInOrder(mine, (c) => c.id, query);
    return response(200).json({
      ...page,
      items: page.items.map((c) => withIgnored(viewChannel(c, true))),
    });
  }),
  http.post('/channels', async ({ request, response }) => {
    const body = await request.json();
    const name = channelName(body.name);
    if (!name) return response('default').json(problem(422), { status: 422 });
    const refused = state.channels.some((c) => c.name === name) ? 409 : sealed.sealedChannel(body);
    if (refused) return response('default').json(problem(refused), { status: refused });
    const c = addChannel(name, me(), [me()], sealed.channelOptions(body));
    emitChannelsChanged(c.id);
    return response(201).json(viewChannel(c));
  }),
  http.post('/direct-channels', async ({ request, response }) => {
    const body = await request.json();
    const people = [...new Set([me(), ...body.userIds])].sort();
    const c =
      state.channels.find((x) => x.directMembers?.join() === people.join()) ?? addDirect(people);
    // Opening a conversation one closed shows it again.
    if (state.hidden.delete(c.id)) emitChannelsChanged(c.id);
    return response(200).json(viewChannel(c));
  }),
  // Before /channels/{channelId}, which would take "by-id" for an id.
  http.get('/channels/by-id', ({ query, response }) => {
    const ids = [...new Set(query.getAll('id'))];
    if (ids.length === 0 || ids.length > 100)
      return response('default').json(problem(400), { status: 400 });
    const items = ids
      .map(find)
      .filter((c) => c !== undefined)
      .filter(reads);
    return response(200).json({ items: items.map((c) => viewChannel(c)) });
  }),
  http.get('/channels/{channelId}', ({ params, response }) => {
    const c = find(params.channelId);
    return c && reads(c)
      ? response(200).json({
          ...viewChannel(c),
          mayNotifyAll: mayNotifyAll(c),
          mayPost: mayPost(c),
        })
      : response('default').json(problem(404), notFound);
  }),
  http.post('/channels/{channelId}/join', ({ params, response }) => {
    const c = find(params.channelId);
    if (!c) return response('default').json(problem(404), notFound);
    if (!state.members.get(c.id)?.has(me())) {
      membershipLine(c.id, me(), me(), true);
      state.members.get(c.id)?.add(me());
      membersChanged('member.added', c.id, me());
    }
    return response(200).json(viewChannel(c));
  }),
  http.post('/channels/{channelId}/read', async ({ params, request, response }) => {
    const body = await request.json();
    // The same message again records the time, which reads an answer
    // that closed since.
    if ((state.reads.get(params.channelId) ?? '') <= body.messageId) {
      state.reads.set(params.channelId, body.messageId);
      state.readAt.set(params.channelId, stamp());
    }
    seen(params.channelId, body.messageId);
    return response(204).empty();
  }),
  http.get('/channels/{channelId}/members', ({ params, response }) =>
    response(200).json({
      items: [...(state.members.get(params.channelId) ?? [])].map((userId) => ({
        userId,
        role: find(params.channelId)?.createdBy === userId ? ('owner' as const) : 'member',
        joinedAt: '2026-11-01T09:00:00Z',
        groups: state.memberGroups.get(params.channelId)?.get(userId) ?? [],
      })),
    }),
  ),
  http.post('/channels/{channelId}/members', async ({ params, request, response }) => {
    const body = await request.json();
    membershipLine(params.channelId, body.userId, me(), true);
    state.members.get(params.channelId)?.add(body.userId);
    // In by hand now, also one who came through a group (docs/explanation/user-groups.md).
    state.memberGroups.get(params.channelId)?.delete(body.userId);
    membersChanged('member.added', params.channelId, body.userId);
    return response(200).json({
      userId: body.userId,
      role: 'member',
      joinedAt: '2026-11-01T09:00:00Z',
    });
  }),
  http.delete('/channels/{channelId}/members/{userId}', ({ params, response }) => {
    membershipLine(params.channelId, params.userId, me(), false);
    state.members.get(params.channelId)?.delete(params.userId);
    state.memberGroups.get(params.channelId)?.delete(params.userId);
    dropObserver(params.channelId, params.userId);
    membersChanged('member.removed', params.channelId, params.userId);
    return response(204).empty();
  }),
];

const messageHandlers = [
  http.get('/channels/{channelId}/messages', ({ params, query, response }) => {
    const page = listPage(
      state.messages.filter((m) => m.channelId === params.channelId && inChannel(m)),
      query,
    );
    return page ? response(200).json(page) : response('default').json(missing, notFound);
  }),
  http.post('/channels/{channelId}/messages', async ({ params, request, response }) => {
    const body = await request.json();
    const refused = postRefusal(params.channelId, body) ?? pollRefusal(body);
    if (refused) return response('default').json(problem(refused), { status: refused });
    const posted = sealed.sealedRetry(body.id, findMessage);
    if (posted) return response(201).json(viewMessage(posted));
    const root = body.threadRootId === undefined ? undefined : findMessage(body.threadRootId);
    const m = addMessage(params.channelId, me(), body.markdown.trimEnd(), {
      ...sealed.sealedParts(body),
      attachmentIds: body.attachmentIds ?? [],
      ...(root ? { threadRootId: root.id, alsoInChannel: body.alsoInChannel ?? false } : {}),
      ...(body.priority ? { priority: body.priority } : {}),
    });
    if (body.interaction) addForm(m.id, body.interaction);
    if (body.poll) addPoll(m.id, m.markdown, body.poll);
    if (body.sealedPoll)
      addSealedPoll(m.id, body.sealedPoll, () => {
        emitMessageEvent('poll.closed', m.id, m.authorId);
      });
    emitPosted(m);
    const notAsked = answerMentions(m);
    return response(201).json({
      ...viewMessage(m),
      ...(notAsked.length === 0 ? {} : { notAsked }),
    });
  }),
  // Each as getMessage shows it; one gone or in a channel Ada does not
  // read is unavailable.
  http.get('/messages', ({ request, response }) => {
    const ids = [...new Set(new URL(request.url).searchParams.getAll('messageIds'))];
    const readable = (m: Message) =>
      find(m.channelId)?.kind === 'public' || state.members.get(m.channelId)?.has(me()) === true;
    const found = ids.map(findMessage).filter((m): m is Message => m !== undefined && readable(m));
    return response(200).json({
      items: found.map(viewMessage),
      unavailable: ids.filter((id) => !found.some((m) => m.id === id)),
    });
  }),
  http.get('/messages/{messageId}', ({ params, response }) => {
    const m = findMessage(params.messageId);
    return m
      ? response(200).json(viewMessage(m))
      : response('default').json(problem(404), notFound);
  }),
  http.post('/messages/{messageId}/answers', async ({ params, request, response }) => {
    const m = findMessage(params.messageId);
    if (!m) return response('default').json(problem(404), notFound);
    const body = await request.json();
    const reply = askAgain(m, body.agentId);
    return reply
      ? response(201).json(viewMessage(reply))
      : response('default').json(problem(409), { status: 409 });
  }),
  http.get('/messages/{messageId}/replies', ({ params, query, response }) => {
    const page = listPage(
      state.messages.filter((m) => m.threadRootId === params.messageId),
      query,
    );
    return page ? response(200).json(page) : response('default').json(missing, notFound);
  }),
  http.patch('/messages/{messageId}', async ({ params, request, response }) => {
    const m = findMessage(params.messageId);
    if (!m) return response('default').json(problem(404), notFound);
    const body = await request.json();
    const refused = sealed.sealedEdit(find(m.channelId), m, body);
    if (refused) return response('default').json(problem(refused), { status: refused });
    if (
      body.markdown !== undefined &&
      (changesQuote(m, body.markdown) || textRefused(body.markdown))
    )
      return response('default').json(problem(422), { status: 422 });
    m.editedAt = new Date().toISOString();
    m.attachments.push(...mockAttach(body.attachmentIds ?? [], m.channelId, m.id));
    if (body.markdown !== undefined) {
      m.markdown = body.markdown;
      const versions = state.versions.get(m.id) ?? [];
      versions.push({ version: versions.length + 1, markdown: m.markdown, createdAt: m.editedAt });
      state.versions.set(m.id, versions);
    }
    emitMessage('message.edited', m);
    return response(200).json(viewMessage(m));
  }),
  http.delete('/messages/{messageId}', ({ params, response }) => {
    const m = findMessage(params.messageId);
    if (m) {
      Object.assign(m, { deleted: true, markdown: '', attachments: [] });
      emitMessage('message.deleted', m);
    }
    forgetMessage(params.messageId);
    state.versions.delete(params.messageId);
    return response(204).empty();
  }),
  http.get('/messages/{messageId}/versions', ({ params, response }) =>
    response(200).json({ items: state.versions.get(params.messageId) ?? [] }),
  ),
];

export const chatHandlers = [...channelHandlers, ...messageHandlers];
