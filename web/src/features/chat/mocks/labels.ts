// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Channel labels on the mock server (ADR 0037): the admins' set, and the
// labels a channel's owners and admins put on it, with the events the
// server sends.
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { problem } from '../../../mocks/problem';
import { mockRealtime } from '../../../mocks/realtime';
import { mockIsGuest, mockMe } from '../../identity/mocks/identity';
import { me, state } from './chatState';

type Label = components['schemas']['Label'];

const seed: Label[] = [
  { id: '01970000-0000-7000-8000-0000000000a1', name: 'customer' },
  { id: '01970000-0000-7000-8000-0000000000a2', name: 'project' },
];

let labels: Label[] = [...seed];
/** The labels on each channel, by id. */
const on = new Map<string, Set<string>>();

export function resetLabelsMock() {
  labels = [...seed];
  on.clear();
}

/** Puts the seeded label named `name` on the channel, for tests. */
export function mockLabelOn(channelId: string, name: string) {
  const l = labels.find((x) => x.name === name);
  if (l) on.set(channelId, (on.get(channelId) ?? new Set()).add(l.id));
}

/** The id of the label named `name`, for tests. */
export function mockLabelId(name: string): string {
  return labels.find((x) => x.name === name)?.id ?? '';
}

/** Whether the channel has the label, for the directory. */
export function channelHasLabel(channelId: string, labelId: string): boolean {
  return on.get(channelId)?.has(labelId) ?? false;
}

const isAdmin = () => mockMe().role === 'admin';
const byName = (list: Label[]) =>
  [...list].sort((a, b) => a.name.toLowerCase().localeCompare(b.name.toLowerCase()));

function setChanged(labelId: string) {
  mockRealtime.emit('public-channels', { type: 'labels.changed', labelId });
}

function channelChanged(channelId: string, labelId: string) {
  mockRealtime.emit(`channel:${channelId}`, { type: 'channel_labels.changed', channelId, labelId });
}

/** Why a name is refused: none, too long, or taken ignoring case. */
function refusedName(name: string, id?: string) {
  const trimmed = name.trim();
  if (trimmed === '' || trimmed.length > 40) return problem(422);
  if (labels.some((l) => l.id !== id && l.name.toLowerCase() === trimmed.toLowerCase()))
    return problem(409);
  return undefined;
}

/** Why the caller may not change the channel's labels: an owner or an
 * admin, never in a direct conversation or an archived channel. */
function refusedOn(channelId: string, labelId: string) {
  const c = state.channels.find((x) => x.id === channelId);
  if (!c) return problem(404);
  if (c.kind === 'direct' || (c.createdBy !== me() && !isAdmin())) return problem(403);
  if (c.archived) return problem(409);
  if (!labels.some((l) => l.id === labelId)) return problem(404);
  return undefined;
}

export const labelHandlers = [
  http.get('/labels', ({ response }) =>
    mockIsGuest()
      ? response('default').json(problem(403), { status: 403 })
      : response(200).json({ items: byName(labels) }),
  ),
  http.get('/labels/{labelId}', ({ params, response }) => {
    if (mockIsGuest()) return response('default').json(problem(403), { status: 403 });
    const l = labels.find((x) => x.id === params.labelId);
    return l ? response(200).json(l) : response('default').json(problem(404), { status: 404 });
  }),
  http.post('/labels', async ({ request, response }) => {
    if (!isAdmin()) return response('default').json(problem(403), { status: 403 });
    const { name } = await request.json();
    const no = refusedName(name);
    if (no) return response('default').json(no, { status: no.status });
    const l = { id: crypto.randomUUID(), name: name.trim() };
    labels = [...labels, l];
    setChanged(l.id);
    return response(201).json(l);
  }),
  http.patch('/labels/{labelId}', async ({ params, request, response }) => {
    if (!isAdmin()) return response('default').json(problem(403), { status: 403 });
    const was = labels.find((x) => x.id === params.labelId);
    if (!was) return response('default').json(problem(404), { status: 404 });
    const { name } = await request.json();
    const no = refusedName(name, was.id);
    if (no) return response('default').json(no, { status: no.status });
    const l = { ...was, name: name.trim() };
    labels = labels.map((x) => (x.id === l.id ? l : x));
    setChanged(l.id);
    return response(200).json(l);
  }),
  http.delete('/labels/{labelId}', ({ params, response }) => {
    if (!isAdmin()) return response('default').json(problem(403), { status: 403 });
    if (!labels.some((x) => x.id === params.labelId))
      return response('default').json(problem(404), { status: 404 });
    labels = labels.filter((x) => x.id !== params.labelId);
    setChanged(params.labelId);
    for (const [channelId, set] of on) {
      if (set.delete(params.labelId)) channelChanged(channelId, params.labelId);
    }
    return response(204).empty();
  }),
  http.get('/channels/{channelId}/labels', ({ params, response }) => {
    const set = on.get(params.channelId) ?? new Set();
    return response(200).json({ items: byName(labels.filter((l) => set.has(l.id))) });
  }),
  http.put('/channels/{channelId}/labels/{labelId}', ({ params, response }) => {
    const no = refusedOn(params.channelId, params.labelId);
    if (no) return response('default').json(no, { status: no.status });
    const set = on.get(params.channelId) ?? new Set();
    if (!set.has(params.labelId)) {
      on.set(params.channelId, set.add(params.labelId));
      channelChanged(params.channelId, params.labelId);
    }
    return response(204).empty();
  }),
  http.delete('/channels/{channelId}/labels/{labelId}', ({ params, response }) => {
    const c = state.channels.find((x) => x.id === params.channelId);
    if (!c) return response('default').json(problem(404), { status: 404 });
    if (c.kind === 'direct' || (c.createdBy !== me() && !isAdmin()))
      return response('default').json(problem(403), { status: 403 });
    if (on.get(params.channelId)?.delete(params.labelId))
      channelChanged(params.channelId, params.labelId);
    return response(204).empty();
  }),
];
