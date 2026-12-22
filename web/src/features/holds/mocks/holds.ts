// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { problem } from '../../../mocks/problem';
import { mockRealtime } from '../../../mocks/realtime';
import { mockAccounts } from '../../identity/mocks/identity';
import { pageInOrder } from '../../../mocks/keyset';

type Hold = components['schemas']['Hold'];
type HoldExport = components['schemas']['HoldExport'];
type HoldChannel = components['schemas']['HoldChannel'];
type HoldStep = components['schemas']['HoldStep'];

// Legal holds as the server keeps them: only a compliance account uses
// them, every step needs a reason, an export is written at once here and
// downloads once. A change tells the caller on their own topic.

const channels: HoldChannel[] = [
  { id: '0193a5d0-0000-7000-f000-000000000001', name: 'deal-room', kind: 'private' },
  { id: '0193a5d0-0000-7000-f000-000000000002', name: 'general', kind: 'public' },
];

const state = {
  holds: new Map<string, Hold>(),
  exports: new Map<string, HoldExport>(),
  settings: { encryptedChannelsForbidden: false } as components['schemas']['HoldSettings'],
  /** Every step with its reason, oldest first; the settings' have no hold. */
  steps: [] as { holdId: string | undefined; step: HoldStep }[],
};

const me = () => mockAccounts()[0];
const compliance = () => me()?.role === 'compliance';
const forbidden = () => problem(403);

/** Starts the mock with no hold; tests call it. */
export function resetHoldsMock() {
  state.holds.clear();
  state.exports.clear();
  state.steps = [];
  state.settings = { encryptedChannelsForbidden: false };
}
resetHoldsMock();

function changed() {
  mockRealtime.emit(`user:${me()?.id ?? ''}`, { type: 'hold.updated' });
}

function holdOf(body: components['schemas']['HoldInput'], prev?: Hold): Hold {
  const now = new Date().toISOString();
  return {
    id: prev?.id ?? crypto.randomUUID(),
    matter: body.matter,
    description: body.description ?? '',
    custodians: body.custodians.map((id) => {
      const a = mockAccounts().find((p) => p.id === id);
      return { personId: id, name: a?.displayName ?? '', email: a?.email ?? '' };
    }),
    channels: body.channels.map(
      (id) => channels.find((c) => c.id === id) ?? { id, name: '', kind: 'unknown' },
    ),
    ...(body.from ? { from: body.from } : {}),
    ...(body.to ? { to: body.to } : {}),
    active: true,
    version: (prev?.version ?? 0) + 1,
    createdAt: prev?.createdAt ?? now,
    updatedAt: now,
  };
}

const invalid = (body: { reason: string }) => body.reason.trim() === '';

/** Why a change of a hold is refused before its body is read: the caller is
 * no compliance account, or there is no such hold. */
const refusal = (prev: Hold | undefined) => (!compliance() ? 403 : !prev ? 404 : undefined);

/** Keeps a step with its reason, as the server does beside the audit log. */
function step(holdId: string | undefined, action: string, reason: string, exportId?: string) {
  const actor = me();
  state.steps.push({
    holdId,
    step: {
      id: crypto.randomUUID(),
      action,
      reason,
      at: new Date().toISOString(),
      ...(actor ? { actorId: actor.id } : {}),
      ...(exportId ? { exportId } : {}),
    },
  });
}

/** The steps of a hold, or the settings' for none, newest first. */
const stepsOf = (holdId?: string) => ({
  items: state.steps
    .filter((s) => s.holdId === holdId)
    .reverse()
    .map((s) => s.step),
});

export const holdsHandlers = [
  http.get('/holds', ({ query, response }) => {
    if (!compliance()) return response('default').json(forbidden(), { status: 403 });
    const holds = [...state.holds.values()].reverse();
    return response(200).json(pageInOrder(holds, (hold) => hold.id, query));
  }),
  http.post('/holds', async ({ request, response }) => {
    if (!compliance()) return response('default').json(forbidden(), { status: 403 });
    const body = await request.json();
    if (invalid(body) || body.custodians.length + body.channels.length === 0)
      return response('default').json(problem(422, 'reason: required'), { status: 422 });
    const hold = holdOf(body);
    state.holds.set(hold.id, hold);
    step(hold.id, 'created', body.reason);
    changed();
    return response(201).json(hold);
  }),
  http.put('/holds/{holdId}', async ({ params, request, response }) => {
    const prev = state.holds.get(params.holdId);
    const refused = refusal(prev);
    if (refused !== undefined || !prev)
      return response('default').json(problem(refused ?? 404), { status: refused ?? 404 });
    const body = await request.json();
    if (body.version !== prev.version || !prev.active)
      return response('default').json(problem(409), { status: 409 });
    const hold = holdOf(body, prev);
    state.holds.set(hold.id, hold);
    step(hold.id, 'updated', body.reason);
    changed();
    return response(200).json(hold);
  }),
  http.post('/holds/{holdId}/release', async ({ params, request, response }) => {
    const body = await request.json();
    const prev = state.holds.get(params.holdId);
    const refused = refusal(prev);
    if (refused !== undefined || !prev)
      return response('default').json(problem(refused ?? 404), { status: refused ?? 404 });
    if (invalid(body)) return response('default').json(problem(422), { status: 422 });
    if (!prev.active) return response('default').json(problem(409), { status: 409 });
    const now = new Date().toISOString();
    const hold: Hold = {
      ...prev,
      active: false,
      releasedAt: now,
      updatedAt: now,
      version: prev.version + 1,
    };
    state.holds.set(hold.id, hold);
    step(hold.id, 'released', body.reason);
    changed();
    return response(200).json(hold);
  }),
  ...exportHandlers(),
  http.get('/hold-settings', ({ response }) => response(200).json(state.settings)),
  http.put('/hold-settings', async ({ request, response }) => {
    if (!compliance()) return response('default').json(forbidden(), { status: 403 });
    const body = await request.json();
    if (invalid(body)) return response('default').json(problem(422), { status: 422 });
    state.settings = {
      encryptedChannelsForbidden: body.encryptedChannelsForbidden,
      updatedAt: new Date().toISOString(),
    };
    step(undefined, 'settingsUpdated', body.reason);
    changed();
    return response(200).json(state.settings);
  }),
  http.get('/hold-settings/steps', ({ response }) => {
    if (!compliance()) return response('default').json(forbidden(), { status: 403 });
    return response(200).json(stepsOf());
  }),
  http.get('/holds/{holdId}/steps', ({ params, response }) => {
    if (!compliance()) return response('default').json(forbidden(), { status: 403 });
    if (!state.holds.has(params.holdId))
      return response('default').json(problem(404), { status: 404 });
    return response(200).json(stepsOf(params.holdId));
  }),
  http.get('/hold-channels', ({ query, response }) => {
    const q = (query.get('q') ?? '').toLowerCase();
    return response(200).json({ items: channels.filter((c) => c.name.startsWith(q)) });
  }),
  http.get('/hold-export-key', ({ response }) =>
    response(200).json({
      keyId: '3f2a9c1b7d4e5f60',
      algorithm: 'Ed25519',
      publicKey: 'MCowBQYDK2VwAyEAGb9ECWmEzf6FQbrBZ9w7lshQhqowtrbLDFw4rXAxZuE=',
      pem: '-----BEGIN PUBLIC KEY-----\nMCowBQYDK2VwAyEAGb9ECWmEzf6FQbrBZ9w7lshQhqowtrbLDFw4rXAxZuE=\n-----END PUBLIC KEY-----\n',
    }),
  ),
];

/** A hold's exports: asked for, ready at once, downloaded once. */
function exportHandlers() {
  return [
    http.get('/holds/{holdId}/exports', ({ params, response }) =>
      response(200).json({
        items: [...state.exports.values()].filter((e) => e.holdId === params.holdId).reverse(),
      }),
    ),
    http.post('/holds/{holdId}/exports', async ({ params, request, response }) => {
      if (!compliance()) return response('default').json(forbidden(), { status: 403 });
      const body = await request.json();
      if (invalid(body)) return response('default').json(problem(422), { status: 422 });
      const now = new Date().toISOString();
      const e: HoldExport = {
        id: crypto.randomUUID(),
        holdId: params.holdId,
        state: 'ready',
        requestedAt: now,
        finishedAt: now,
        size: 4,
        messages: 3,
        files: 1,
        conversations: 1,
      };
      state.exports.set(e.id, e);
      step(params.holdId, 'exportRequested', body.reason, e.id);
      changed();
      return response(202).json(e);
    }),
    http.get('/holds/{holdId}/exports/{exportId}', ({ params, response }) => {
      const e = state.exports.get(params.exportId);
      return e ? response(200).json(e) : response('default').json(problem(404), { status: 404 });
    }),
    http.post(
      '/holds/{holdId}/exports/{exportId}/download',
      async ({ params, request, response }) => {
        const e = state.exports.get(params.exportId);
        if (!compliance()) return response('default').json(forbidden(), { status: 403 });
        if (!e) return response('default').json(problem(404), { status: 404 });
        const body = await request.json();
        if (invalid(body)) return response('default').json(problem(422), { status: 422 });
        if (e.state !== 'ready') return response('default').json(problem(410), { status: 410 });
        state.exports.set(e.id, {
          ...e,
          state: 'downloaded',
          downloadedAt: new Date().toISOString(),
        });
        step(params.holdId, 'exportDownloaded', body.reason, e.id);
        changed();
        return response.untyped(
          new Response(new Uint8Array([0x50, 0x4b, 5, 6]), {
            headers: { 'Content-Type': 'application/zip' },
          }),
        );
      },
    ),
  ];
}
