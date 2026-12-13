// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { problem } from '../../../mocks/problem';
import {
  emitTo,
  id,
  me,
  memberOf,
  membersOf,
  ownDevice,
  shown,
  state,
  strays,
} from './encryptionState';
import { keep, keptOf, start, throttled } from './groupRecovery';

type NewCommit = components['schemas']['NewCommit'];

const fail = (status: 403 | 404 | 409 | 422) => ({ body: problem(status), init: { status } });

const addable = (channelId: string, deviceId: string) => {
  const d = state.devices.get(deviceId);
  return d !== undefined && d.revoked !== true && membersOf(channelId).includes(d.userId);
};

/** Whether the device may commit: from its seat, or joining by itself.
 * A new person comes in by a member's add; a further device of someone in
 * the group joins by itself, and a seated one may rejoin. */
function mayCommit(g: { seats: Set<string> }, body: NewCommit) {
  if (g.seats.has(body.deviceId)) return true;
  return body.external && [...g.seats].some((d) => state.devices.get(d)?.userId === me());
}

/** The status the server refuses a commit with, or undefined. */
function commitRefusal(channelId: string, body: NewCommit): 403 | 404 | 409 | 422 | undefined {
  const g = state.groups.get(channelId);
  if (!memberOf(channelId)) return 404;
  if (!g || !ownDevice(body.deviceId)) return 404;
  if (body.epoch !== g.epoch) return 409;
  const added = body.added ?? [];
  const removed = body.removed ?? [];
  if (!mayCommit(g, body)) return 403;
  if (added.some((d) => !addable(channelId, d))) return 422;
  if (!body.external && added.some((d) => g.seats.has(d))) return 409;
  if (removed.some((d) => !g.seats.has(d))) return 409;
  const mine = (d: string) => state.devices.get(d)?.userId === me();
  if (removed.some((d) => !mine(d) && !strays(channelId).includes(d))) return 403;
  return undefined;
}

// Encrypted channels' groups in the mock server: one commit per epoch.
export const groupHandlers = [
  http.get('/encryption/channels/{channelId}/group', ({ params, response }) => {
    const g = state.groups.get(params.channelId);
    if (!memberOf(params.channelId))
      return response('default').json(fail(404).body, fail(404).init);
    if (!g) return response(200).json({});
    const members = membersOf(params.channelId).map((userId) => {
      const identityKey = state.keys.get(userId)?.identityKey;
      const devices = [...state.devices.values()]
        .filter((d) => d.userId === userId && d.revoked !== true)
        .map((d) => ({ ...shown(d), inGroup: g.seats.has(d.id) }));
      return { userId, devices, ...(identityKey ? { identityKey } : {}) };
    });
    return response(200).json({
      group: {
        generation: g.generation,
        ...(g.startedBy ? { startedBy: g.startedBy } : {}),
        startedAt: g.startedAt,
        skipped: g.skipped.slice(0, 50),
        reported: state.reports.some((x) => x.commit.channelId === params.channelId),
        epoch: g.epoch,
        groupInfo: g.groupInfo,
        members,
        strays: strays(params.channelId),
        // Every member's device revoked with a signature, in the group or not.
        revoked: [...state.devices.values()].flatMap((d) =>
          d.revoked && d.revocation && membersOf(params.channelId).includes(d.userId)
            ? [{ ...shown(d), revocation: d.revocation }]
            : [],
        ),
      },
    });
  }),
  http.put('/encryption/channels/{channelId}/group', async ({ params, request, response }) => {
    const body = await request.json();
    if (!memberOf(params.channelId) || !ownDevice(body.deviceId))
      return response('default').json(fail(404).body, fail(404).init);
    if (state.groups.has(params.channelId))
      return response('default').json(fail(409).body, fail(409).init);
    start(params.channelId, body, 0);
    emitTo(`channel:${params.channelId}`, 'encryption.committed', { channelId: params.channelId });
    return response(201).json({ epoch: 0 });
  }),
  http.get('/encryption/channels/{channelId}/commits', ({ params, query, response }) => {
    if (!memberOf(params.channelId))
      return response('default').json(fail(404).body, fail(404).init);
    const since = Number(query.get('since'));
    const kept = keptOf(params.channelId, query.get('generation'));
    if (!kept) return response('default').json(fail(404).body, fail(404).init);
    const items = kept
      .filter((c) => c.channelId === params.channelId && c.epoch >= since)
      .slice(0, 100)
      .map((c) => ({
        epoch: c.epoch,
        deviceId: c.deviceId,
        commit: c.commit,
        groupInfo: c.groupInfo,
        createdAt: c.createdAt,
      }));
    return response(200).json({ items });
  }),
  http.post('/encryption/channels/{channelId}/commits', async ({ params, request, response }) => {
    const body = await request.json();
    const refused = commitRefusal(params.channelId, body);
    if (refused) return response('default').json(fail(refused).body, fail(refused).init);
    if (throttled(params.channelId)) return response('default').json(problem(429), { status: 429 });
    const epoch = keep(params.channelId, body);
    if (!body.external && body.welcome)
      for (const deviceId of body.added ?? []) {
        state.welcomes.push({
          id: id(),
          channelId: params.channelId,
          epoch,
          welcome: body.welcome,
          deviceId,
        });
        const owner = state.devices.get(deviceId)?.userId ?? '';
        emitTo(`user:${owner}`, 'encryption.welcomed', { userId: owner });
      }
    emitTo(`channel:${params.channelId}`, 'encryption.committed', { channelId: params.channelId });
    return response(201).json({ epoch });
  }),
  http.post(
    '/encryption/channels/{channelId}/key-packages',
    async ({ params, request, response }) => {
      if (!memberOf(params.channelId))
        return response('default').json(fail(404).body, fail(404).init);
      const { deviceIds } = await request.json();
      if (deviceIds.some((d) => !addable(params.channelId, d)))
        return response('default').json(fail(422).body, fail(422).init);
      const items = deviceIds.flatMap((deviceId) => {
        const keyPackage = state.packages.get(deviceId)?.shift() ?? state.lastResort.get(deviceId);
        return keyPackage === undefined ? [] : [{ deviceId, keyPackage }];
      });
      return response(200).json({ items });
    },
  ),
  http.get('/encryption/devices/{deviceId}/welcomes', ({ params, response }) => {
    if (!ownDevice(params.deviceId))
      return response('default').json(fail(404).body, fail(404).init);
    const items = state.welcomes
      .filter((w) => w.deviceId === params.deviceId)
      .map((w) => ({ id: w.id, channelId: w.channelId, epoch: w.epoch, welcome: w.welcome }));
    return response(200).json({ items });
  }),
  http.delete('/encryption/devices/{deviceId}/welcomes/{welcomeId}', ({ params, response }) => {
    const before = state.welcomes.length;
    state.welcomes = state.welcomes.filter(
      (w) => !(w.id === params.welcomeId && w.deviceId === params.deviceId),
    );
    return before === state.welcomes.length
      ? response('default').json(fail(404).body, fail(404).init)
      : response(204).empty();
  }),
];
