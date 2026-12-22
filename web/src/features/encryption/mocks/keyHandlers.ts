// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { http } from '../../../mocks/http';
import { problem } from '../../../mocks/problem';
import { emitTo, id, me, now, ownDevice, shown, state } from './encryptionState';

const fail = (status: 403 | 404 | 409 | 422 | 507) => ({ body: problem(status), init: { status } });

/** The backup's entries a generation keeps, as on the server. */
const maxEntries = 20000;

// The person's keys, backup and devices in the mock server.
export const keyHandlers = [
  http.get('/encryption/keys', ({ response }) => {
    const k = state.keys.get(me());
    return response(200).json(k ? { keys: k } : {});
  }),
  http.put('/encryption/keys', async ({ request, response }) => {
    const body = await request.json();
    const reset = state.keys.has(me());
    if (reset && body.reset === false)
      return response('default').json(fail(409).body, fail(409).init);
    if (reset) {
      state.entries = state.entries.filter((e) => e.userId !== me());
      for (const d of state.devices.values()) if (d.userId === me()) d.revoked = true;
    }
    const k = {
      identityKey: body.identityKey,
      recovery: body.recovery,
      passkeys: [body.passkey],
      generation: 1,
      updatedAt: now(),
      recoveryUpdatedAt: now(),
    };
    state.keys.set(me(), k);
    emitTo(`user:${me()}`, 'encryption.keys_changed', { userId: me() });
    return response(200).json(k);
  }),
  http.post('/encryption/keys/renewal', ({ response }) => {
    const k = state.keys.get(me());
    if (!k) return response('default').json(fail(404).body, fail(404).init);
    const renewal = id();
    state.renewals.set(me(), renewal);
    state.entries = state.entries.filter(
      (e) => e.userId !== me() || e.generation !== k.generation + 1,
    );
    return response(201).json({ renewal, generation: k.generation + 1 });
  }),
  http.put('/encryption/keys/recovery', async ({ request, response }) => {
    const k = state.keys.get(me());
    if (!k) return response('default').json(fail(404).body, fail(404).init);
    const body = await request.json();
    if (body.generation !== k.generation + 1 || body.renewal !== state.renewals.get(me()))
      return response('default').json(fail(409).body, fail(409).init);
    state.renewals.delete(me());
    k.recovery = body.recovery;
    k.passkeys = [body.passkey];
    k.generation = body.generation;
    k.recoveryUpdatedAt = now();
    emitTo(`user:${me()}`, 'encryption.keys_changed', { userId: me() });
    return response(200).json({ generation: k.generation });
  }),
  http.delete('/encryption/keys/passkeys/{credentialId}', ({ params, response }) => {
    const k = state.keys.get(me());
    const unUrl = (s: string) => s.replace(/=+$/, '').replace(/\+/g, '-').replace(/\//g, '_');
    const at = k?.passkeys.findIndex((p) => unUrl(p.credentialId) === params.credentialId) ?? -1;
    if (!k || at < 0) return response('default').json(fail(404).body, fail(404).init);
    if (k.passkeys.length <= 1) return response('default').json(fail(409).body, fail(409).init);
    k.passkeys.splice(at, 1);
    emitTo(`user:${me()}`, 'encryption.keys_changed', { userId: me() });
    return response(204).empty();
  }),
  http.post('/encryption/keys/passkeys', async ({ request, response }) => {
    const k = state.keys.get(me());
    if (!k) return response('default').json(fail(404).body, fail(404).init);
    const body = await request.json();
    k.passkeys = [...k.passkeys.filter((p) => p.credentialId !== body.credentialId), body];
    emitTo(`user:${me()}`, 'encryption.keys_changed', { userId: me() });
    return response(204).empty();
  }),
  http.post('/encryption/keys/recovered', ({ response }) => response(204).empty()),
  http.get('/encryption/backup/entries', ({ query, response }) => {
    const after = query.get('cursor') ?? '';
    const items = state.entries
      .filter((e) => e.userId === me() && e.id > after)
      .slice(0, 100)
      .map(({ id, generation, data, createdAt }) => ({ id, generation, data, createdAt }));
    const last = items.at(-1);
    return response(200).json({
      items,
      ...(items.length === 100 && last ? { nextCursor: last.id } : {}),
    });
  }),
  http.post('/encryption/backup/entries', async ({ request, response }) => {
    const k = state.keys.get(me());
    if (!k) return response('default').json(fail(404).body, fail(404).init);
    const body = await request.json();
    const pending =
      body.generation === k.generation + 1 && body.renewal === state.renewals.get(me());
    if (body.generation !== k.generation && !pending)
      return response('default').json(fail(409).body, fail(409).init);
    const mine = state.entries.filter((e) => e.userId === me() && e.generation === body.generation);
    const was = mine.find((e) => e.dedupe === body.dedupe);
    if (was)
      return response(201).json({
        id: was.id,
        generation: was.generation,
        data: was.data,
        createdAt: was.createdAt,
      });
    if (mine.length >= maxEntries) return response('default').json(fail(507).body, fail(507).init);
    const e = { id: id(), generation: body.generation, data: body.data, createdAt: now() };
    state.entries.push({ ...e, userId: me(), dedupe: body.dedupe });
    return response(201).json(e);
  }),
  http.delete('/encryption/backup/entries', ({ query, response }) => {
    const before = Number(query.get('before'));
    const n = state.entries.length;
    state.entries = state.entries.filter((e) => e.userId !== me() || e.generation >= before);
    return response(200).json({ deleted: n - state.entries.length });
  }),
  http.get('/encryption/devices', ({ response }) => {
    const items = [...state.devices.values()]
      .filter((d) => d.userId === me() && d.revoked !== true)
      .map((d) => ({
        ...shown(d),
        name: d.name ?? '',
        keyPackages: state.packages.get(d.id)?.length ?? 0,
      }));
    return response(200).json({ items });
  }),
  http.post('/encryption/devices', async ({ request, response }) => {
    if (!state.keys.has(me())) return response('default').json(fail(409).body, fail(409).init);
    const body = await request.json();
    const d = { id: id(), userId: me(), createdAt: now(), ...body };
    state.devices.set(d.id, d);
    emitTo(`user:${me()}`, 'encryption.devices_changed', { userId: me() });
    return response(201).json(d);
  }),
  http.put('/encryption/devices/{deviceId}/revocation', async ({ params, request, response }) => {
    const d = ownDevice(params.deviceId);
    if (!d) return response('default').json(fail(404).body, fail(404).init);
    d.revoked = true;
    d.revocation = (await request.json()).revocation;
    state.packages.delete(d.id);
    state.lastResort.delete(d.id);
    state.welcomes = state.welcomes.filter((w) => w.deviceId !== d.id);
    emitTo(`user:${me()}`, 'encryption.devices_changed', { userId: me() });
    return response(204).empty();
  }),
  http.post(
    '/encryption/devices/{deviceId}/key-packages',
    async ({ params, request, response }) => {
      if (!ownDevice(params.deviceId))
        return response('default').json(fail(404).body, fail(404).init);
      const body = await request.json();
      const list = [...(state.packages.get(params.deviceId) ?? []), ...body.keyPackages];
      if (list.length > 200) return response('default').json(fail(409).body, fail(409).init);
      state.packages.set(params.deviceId, list);
      if (body.lastResort) state.lastResort.set(params.deviceId, body.lastResort);
      return response(200).json({ count: list.length });
    },
  ),
];
