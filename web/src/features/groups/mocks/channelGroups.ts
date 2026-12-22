// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { state as chat } from '../../chat/mocks/chatState';
import { mockAccounts } from '../../identity/mocks/identity';
import { http } from '../../../mocks/http';
import { problem } from '../../../mocks/problem';
import { mockRealtime } from '../../../mocks/realtime';
import { mockGroups } from './groups';

type Link = components['schemas']['ChannelGroup'];

// Channels' linked groups as the server keeps them (docs/explanation/user-groups.md): a group's
// members join through it and leave with it, one added by hand stays; a
// guest never joins. The channel's owner or an admin links; a default
// link is an admin's.
let links = new Map<string, Link[]>();

/** Starts the links over; tests call it. */
export function resetChannelGroupsMock() {
  links = new Map();
}

const me = () => mockAccounts()[0];
const isAdmin = () => me()?.role === 'admin';

function through(channelId: string) {
  let m = chat.memberGroups.get(channelId);
  if (!m) {
    m = new Map();
    chat.memberGroups.set(channelId, m);
  }
  return m;
}

function emit(type: string, channelId: string, userId: string) {
  mockRealtime.emit(`channel:${channelId}`, { type, channelId, userId });
  mockRealtime.emit(`user:${userId}`, { type: 'channels.changed', channelId });
}

/** The group's members join the channel through it. */
function join(channelId: string, groupId: string, memberIds: string[]) {
  const members = chat.members.get(channelId);
  const by = through(channelId);
  const guests = new Set(
    mockAccounts()
      .filter((u) => u.role === 'guest')
      .map((u) => u.id),
  );
  for (const id of memberIds) {
    if (guests.has(id)) continue;
    if (!members?.has(id)) {
      members?.add(id);
      by.set(id, [groupId]);
      emit('member.added', channelId, id);
    } else if (by.get(id)?.length) by.set(id, [...new Set([...(by.get(id) ?? []), groupId])]);
  }
}

/** Those who came only through the group leave. */
function leave(channelId: string, groupId: string) {
  const by = through(channelId);
  for (const [id, groupIds] of by) {
    if (!groupIds.includes(groupId)) continue;
    const rest = groupIds.filter((g) => g !== groupId);
    if (rest.length > 0) {
      by.set(id, rest);
      continue;
    }
    by.delete(id);
    chat.members.get(channelId)?.delete(id);
    emit('member.removed', channelId, id);
  }
}

/** Whether the caller manages the group: its creator, of a group no
 * provider manages. */
function manages(groupId: string) {
  const g = mockGroups().find((x) => x.id === groupId);
  return g !== undefined && g.createdBy === me()?.id && !g.managed && !g.claim;
}

/** The problem that refuses the caller a link, or undefined: a private
 * channel's owner links only a group they manage. */
function refused(channelId: string, isDefault: boolean, groupId?: string) {
  const c = chat.channels.find((x) => x.id === channelId);
  if (!c) return problem(404);
  const owner = c.createdBy === me()?.id;
  if (c.kind === 'direct' || (isDefault && !isAdmin()) || (!owner && !isAdmin()))
    return problem(403);
  if (groupId !== undefined && c.kind === 'private' && !isAdmin() && !manages(groupId))
    return problem(403);
  return undefined;
}

export const channelGroupHandlers = [
  http.get('/channels/{channelId}/groups', ({ params, response }) =>
    response(200).json({ items: links.get(params.channelId) ?? [] }),
  ),
  http.put('/channels/{channelId}/groups/{groupId}', async ({ params, request, response }) => {
    const body = await request.json();
    const isDefault = body.default ?? false;
    const was = links.get(params.channelId)?.find((l) => l.groupId === params.groupId);
    const no = refused(params.channelId, isDefault || was?.default === true, params.groupId);
    if (no) return response('default').json(no, { status: no.status });
    const g = mockGroups().find((x) => x.id === params.groupId);
    if (!g) return response('default').json(problem(422), { status: 422 });
    const link: Link = {
      groupId: g.id,
      name: g.displayName,
      default: isDefault,
      linkedBy: me()?.id ?? '',
      linkedAt: new Date().toISOString(),
    };
    links.set(params.channelId, [
      ...(links.get(params.channelId) ?? []).filter((l) => l.groupId !== g.id),
      link,
    ]);
    join(params.channelId, g.id, g.memberIds);
    mockRealtime.emit(`channel:${params.channelId}`, {
      type: 'group_links.changed',
      channelId: params.channelId,
    });
    return response(200).json(link);
  }),
  http.delete('/channels/{channelId}/groups/{groupId}', ({ params, response }) => {
    const was = links.get(params.channelId)?.find((l) => l.groupId === params.groupId);
    if (!was) return response('default').json(problem(404), { status: 404 });
    const no = refused(params.channelId, was.default);
    if (no) return response('default').json(no, { status: no.status });
    links.set(
      params.channelId,
      (links.get(params.channelId) ?? []).filter((l) => l !== was),
    );
    leave(params.channelId, params.groupId);
    mockRealtime.emit(`channel:${params.channelId}`, {
      type: 'group_links.changed',
      channelId: params.channelId,
    });
    return response(204).empty();
  }),
];
