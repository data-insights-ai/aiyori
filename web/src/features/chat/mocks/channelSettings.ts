// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A channel's settings on the mock server (updateChannel), and announcement
// channels: the poster lists and who may post, react and reply, as the
// server's mayAct decides.
import type { components } from '../../../api/schema.gen';
import { setAssistantMode } from '../../assistant/mocks/answers';
import { http } from '../../../mocks/http';
import { problem } from '../../../mocks/problem';
import { mockRealtime } from '../../../mocks/realtime';
import { mockGroups } from '../../groups/mocks/groups';
import { mockAccounts, mockIsGuest } from '../../identity/mocks/identity';
import { me, reads, state, viewChannel } from './chatState';
import { recordChanges } from './systemMessages';

type Channel = components['schemas']['Channel'];
type Poster = components['schemas']['ChannelPoster'];

/** Each channel's posters, in the order they were named. */
const posters = new Map<string, Poster[]>();

export function resetPostingMock() {
  posters.clear();
}

/** Seeds a channel's posters, for the demo and tests. */
export function mockPosters(channelId: string, list: Poster[]) {
  posters.set(channelId, list);
}

/** A name as the server stores it, undefined for one it refuses (422). */
export function channelName(raw: string): string | undefined {
  const name = raw.trim().replace(/^#/, '').trim().toLowerCase();
  return /^[a-z0-9][a-z0-9_-]{0,79}$/.test(name) ? name : undefined;
}

/** A channel's new name, none for a change that keeps it. */
const renamed = (raw: string | undefined) =>
  raw === undefined ? {} : { name: channelName(raw) ?? raw };

const owns = (c: Channel) => c.createdBy === me() || mockAccounts()[0]?.role === 'admin';

/** Whether the caller posts in c: everyone in a channel that is no
 * announcement channel; else its owner, an admin, a named poster, or a
 * person in a named group (a guest only when named). */
export function mayPost(c: Channel): boolean {
  if (!state.members.get(c.id)?.has(me())) return false;
  if (c.postingMode !== 'announcement' || owns(c)) return true;
  const list = posters.get(c.id) ?? [];
  if (list.some((p) => p.kind === 'account' && p.id === me())) return true;
  if (mockIsGuest()) return false;
  const groups = new Set(list.filter((p) => p.kind === 'group').map((p) => p.id));
  return mockGroups().some((g) => groups.has(g.id) && g.memberIds.includes(me()));
}

/** Why the server refuses what the caller adds to c (a post, a reply
 * that stays in its thread, a reaction), undefined when it takes it. */
export function postingRefusal(c: Channel, act: 'post' | 'reply' | 'react'): 403 | undefined {
  if (c.postingMode !== 'announcement' || mayPost(c)) return undefined;
  if (act === 'reply' && c.readerReplies) return undefined;
  if (act === 'react' && c.readerReactions) return undefined;
  return 403;
}

/** The posting mode and readers' rights a change names. */
function postingOf(body: components['schemas']['ChannelChange']): Partial<Channel> {
  const { postingMode, readerReactions, readerReplies } = body;
  return {
    ...(postingMode === undefined ? {} : { postingMode }),
    ...(readerReactions === undefined ? {} : { readerReactions }),
    ...(readerReplies === undefined ? {} : { readerReplies }),
  };
}

/** Sets c's own autonomy; workspace follows the workspace's default, as on the server. */
function setAutonomy(c: Channel, autonomy: components['schemas']['ChannelChange']['autonomy']) {
  if (autonomy === 'workspace') delete c.autonomy;
  else if (autonomy !== undefined) c.autonomy = autonomy;
}

export const channelSettingsHandlers = [
  http.patch('/channels/{channelId}', async ({ params, request, response }) => {
    const c = state.channels.find((x) => x.id === params.channelId);
    if (!c) return response('default').json(problem(404), { status: 404 });
    const body = await request.json();
    const unnamed = body.name !== undefined && channelName(body.name) === undefined;
    const refused = unnamed ? 422 : body.agent && setAssistantMode(c, body.agent);
    if (refused) return response('default').json(problem(refused), { status: refused });
    const before = { ...c };
    Object.assign(c, {
      ...renamed(body.name),
      ...(body.topic === undefined ? {} : { topic: body.topic }),
      ...(body.archived === undefined ? {} : { archived: body.archived }),
      ...(body.description === undefined ? {} : { description: body.description.trim() }),
      ...(body.isDefault === undefined ? {} : { isDefault: body.isDefault }),
      ...(body.linkPreviews === undefined ? {} : { linkPreviews: body.linkPreviews }),
      ...postingOf(body),
    });
    setAutonomy(c, body.autonomy);
    // Made private for good, and no default any more, as on the server.
    if (body.kind === 'private' && c.kind === 'public')
      Object.assign(c, { kind: 'private', isDefault: false });
    else if (body.kind !== undefined && body.kind !== c.kind)
      return response('default').json(problem(409), { status: 409 });
    recordChanges(before, c, me());
    return response(200).json(viewChannel(c));
  }),
  http.get('/channels/{channelId}/posters', ({ params, response }) => {
    const c = state.channels.find((x) => x.id === params.channelId);
    if (!c || !reads(c)) return response('default').json(problem(404), { status: 404 });
    return response(200).json({ items: posters.get(c.id) ?? [] });
  }),
  http.put('/channels/{channelId}/posters', async ({ params, request, response }) => {
    const c = state.channels.find((x) => x.id === params.channelId);
    if (!c || !reads(c)) return response('default').json(problem(404), { status: 404 });
    if (c.kind === 'direct' || !owns(c))
      return response('default').json(problem(403), { status: 403 });
    const body = await request.json();
    const list = body.items.filter((p, i) => body.items.findIndex((x) => x.id === p.id) === i);
    posters.set(c.id, list);
    mockRealtime.emit(`channel:${c.id}`, { type: 'channel.updated', channelId: c.id });
    return response(200).json({ items: list });
  }),
];
