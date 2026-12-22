// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { state as chat } from '../../chat/mocks/chatState';
import { http } from '../../../mocks/http';
import { mockAccounts, mockAllAccounts } from '../../identity/mocks/identity';
import { mockSignOnProviders } from '../../identity/mocks/signOn';
import { mockRealtime } from '../../../mocks/realtime';
import { mockGroupCreation } from '../../workspace/mocks/workspace';
import { generatedName, seededLarge } from '../../../mocks/scale';
import { problem } from '../../../mocks/problem';

type Group = components['schemas']['Group'];

// Groups as the server keeps them (docs/explanation/user-groups.md): a unique lower-case handle,
// enabled people as members; the creator and admins change a group, every
// member may leave. Ada created @backend (Bob, Devika and herself) and
// @design (Carla and herself).
const reserved = ['channel', 'here', 'everyone'];
const handlePattern = /^[a-z0-9][a-z0-9._-]{0,39}$/;
let groups: Group[] = [];

/** The groups as the server keeps them, for the channels' links. */
export const mockGroups = () => groups.map(shown);

const me = () => mockAccounts()[0];

/** Starts the groups over with the demo's; tests call it. */
export function resetGroupsMock() {
  const [ada, bob, carla, devika] = mockAccounts().map((u) => u.id);
  const at = '2026-11-01T09:00:00Z';
  const group = (n: string, handle: string, displayName: string, memberIds: string[]): Group => ({
    id: `0193a5d0-0000-7000-8000-0000000c000${n}`,
    handle,
    displayName,
    createdBy: ada ?? '',
    createdAt: at,
    updatedAt: at,
    memberIds,
  });
  groups = [
    group(
      '1',
      'backend',
      'Backend',
      [bob, devika, ada].filter((id) => id !== undefined),
    ),
    group(
      '2',
      'design',
      'Design',
      [carla, ada].filter((id) => id !== undefined),
    ),
    // Okta's provisioning manages @sales (docs/explanation/provisioning.md): only it changes it.
    {
      ...group(
        '3',
        'sales',
        'Sales',
        [bob, carla].filter((id) => id !== undefined),
      ),
      managed: true,
      managedBy: 'Okta',
    },
  ];
  if (seededLarge) {
    // The large seed (scale.ts): 30 more groups of up to 60 colleagues.
    const people = mockAllAccounts()
      .filter((u) => u.kind === 'person')
      .map((u) => u.id);
    for (let n = 0; n < 30; n += 1) {
      const name = generatedName(n);
      groups.push({
        ...group('0', name, name.replace('-', ' '), people.slice(n * 5, n * 5 + 2 * n)),
        id: `0193a5d0-0000-7000-8000-0000000d${String(n).padStart(4, '0')}`,
      });
    }
  }
}
resetGroupsMock();

/** The group as shown: its enabled people only. */
function shown(g: Group): Group {
  const enabled = new Set(
    mockAllAccounts()
      .filter((u) => !u.disabled && u.kind === 'person')
      .map((u) => u.id),
  );
  return { ...g, memberIds: g.memberIds.filter((id) => enabled.has(id)) };
}

const changed = (id: string) => {
  mockRealtime.emit('directory', { type: 'group.updated', groupId: id });
};

/** Someone joined or left a group: the group's news, and theirs on their
 * own topic, as the server sends it. */
const memberChanged = (
  type: 'group.member_added' | 'group.member_removed',
  id: string,
  userId: string,
) => {
  changed(id);
  mockRealtime.emit(`user:${userId}`, { type, groupId: id, userId });
};

/** The handle, or a problem with it. */
function handleOf(raw: string, id?: string): string | ReturnType<typeof problem<409 | 422>> {
  const handle = raw.trim().replace(/^@/, '').toLowerCase();
  if (!handlePattern.test(handle) || reserved.includes(handle)) return problem(422, 'handle');
  if (groups.some((g) => g.handle === handle && g.id !== id))
    return problem(409, 'handle is taken');
  return handle;
}

const mayManage = (g: Group) => me()?.role === 'admin' || g.createdBy === me()?.id;

/** Why the caller may not change g (403, or 409 for a group its identity
 * provider manages); undefined when they may. */
function refused(g: Group, self: boolean): ReturnType<typeof problem<403 | 409>> | undefined {
  if (g.managed)
    return problem(409, 'the group is managed by its identity provider; change it there');
  return mayManage(g) || self ? undefined : problem(403);
}

/** The group to change, or the problem that refuses the change. */
function changeable(id: string, self = false): Group | ReturnType<typeof problem<403 | 404 | 409>> {
  const g = groups.find((x) => x.id === id);
  if (!g) return problem(404);
  return refused(g, self) ?? g;
}

export const groupHandlers = [
  http.get('/groups', ({ response }) =>
    response(200).json({
      items: [...groups].sort((a, b) => a.handle.localeCompare(b.handle)).map(shown),
    }),
  ),
  http.post('/groups', async ({ request, response }) => {
    if (mockGroupCreation() === 'admins' && me()?.role !== 'admin')
      return response('default').json(problem(403), { status: 403 });
    const body = await request.json();
    const handle = handleOf(body.handle);
    if (typeof handle !== 'string')
      return response('default').json(handle, { status: handle.status });
    const now = new Date().toISOString();
    const g: Group = {
      id: crypto.randomUUID(),
      handle,
      displayName: body.displayName.trim(),
      createdBy: me()?.id ?? '',
      createdAt: now,
      updatedAt: now,
      memberIds: [...new Set(body.memberIds ?? [])],
    };
    groups.push(g);
    changed(g.id);
    return response(201).json(shown(g));
  }),
  http.get('/groups/{groupId}', ({ params, response }) => {
    const g = groups.find((x) => x.id === params.groupId);
    return g
      ? response(200).json(shown(g))
      : response('default').json(problem(404), { status: 404 });
  }),
  http.patch('/groups/{groupId}', async ({ params, request, response }) => {
    const g = changeable(params.groupId);
    if ('status' in g) return response('default').json(g, { status: g.status });
    const body = await request.json();
    if (body.handle !== undefined) {
      const handle = handleOf(body.handle, g.id);
      if (typeof handle !== 'string')
        return response('default').json(handle, { status: handle.status });
      g.handle = handle;
    }
    if (body.displayName !== undefined) g.displayName = body.displayName.trim();
    g.updatedAt = new Date().toISOString();
    changed(g.id);
    return response(200).json(shown(g));
  }),
  http.delete('/groups/{groupId}', ({ params, response }) => {
    const g = changeable(params.groupId);
    if ('status' in g) return response('default').json(g, { status: g.status });
    groups = groups.filter((x) => x !== g);
    changed(g.id);
    return response(204).empty();
  }),
  http.put('/groups/{groupId}/members/{userId}', ({ params, response }) => {
    const g = changeable(params.groupId);
    if ('status' in g) return response('default').json(g, { status: g.status });
    if (g.claim) return response('default').json(problem(409), { status: 409 });
    if (!g.memberIds.includes(params.userId)) g.memberIds.push(params.userId);
    memberChanged('group.member_added', g.id, params.userId);
    return response(200).json(shown(g));
  }),
  http.delete('/groups/{groupId}/members/{userId}', ({ params, response }) => {
    const g = changeable(params.groupId, params.userId === me()?.id);
    if ('status' in g) return response('default').json(g, { status: g.status });
    if (g.claim) return response('default').json(problem(409), { status: 409 });
    g.memberIds = g.memberIds.filter((id) => id !== params.userId);
    memberChanged('group.member_removed', g.id, params.userId);
    return response(200).json(shown(g));
  }),
  http.put('/groups/{groupId}/claim', async ({ params, request, response }) => {
    const g = groups.find((x) => x.id === params.groupId);
    if (!g) return response('default').json(problem(404), { status: 404 });
    if (me()?.role !== 'admin') return response('default').json(problem(403), { status: 403 });
    if (g.managed) return response('default').json(problem(409), { status: 409 });
    const body = await request.json();
    const p = mockSignOnProviders().find((x) => x.id === body.providerId);
    if (!p) return response('default').json(problem(422, 'providerId'), { status: 422 });
    g.claim = { providerId: p.id, providerName: p.name, claim: body.claim.trim() };
    changed(g.id);
    return response(200).json(shown(g));
  }),
  http.delete('/groups/{groupId}/claim', ({ params, response }) => {
    const g = groups.find((x) => x.id === params.groupId);
    if (!g) return response('default').json(problem(404), { status: 404 });
    if (me()?.role !== 'admin') return response('default').json(problem(403), { status: 403 });
    delete g.claim;
    changed(g.id);
    return response(200).json(shown(g));
  }),
  http.post('/channels/{channelId}/groups', async ({ params, request, response }) => {
    const { groupId } = await request.json();
    const g = groups.find((x) => x.id === groupId);
    const members = chat.members.get(params.channelId);
    if (!members) return response('default').json(problem(404), { status: 404 });
    if (!g) return response('default').json(problem(422), { status: 422 });
    const added = shown(g).memberIds.filter((id) => !members.has(id));
    for (const id of added) {
      members.add(id);
      mockRealtime.emit(`channel:${params.channelId}`, {
        type: 'member.added',
        channelId: params.channelId,
        userId: id,
      });
      mockRealtime.emit(`user:${id}`, { type: 'channels.changed', channelId: params.channelId });
    }
    return response(200).json({
      items: added.map((userId) => ({
        userId,
        role: 'member',
        joinedAt: new Date().toISOString(),
      })),
    });
  }),
];
