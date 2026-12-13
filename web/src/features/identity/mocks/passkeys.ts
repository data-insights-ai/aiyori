// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { problem } from '../../../mocks/problem';
import { mockRealtime } from '../../../mocks/realtime';
import { mockAccounts } from './identity';

type Passkey = components['schemas']['Passkey'];

// The passkeys of each account, as the server keeps them: everyone has a
// laptop's and a phone's, Carla only a laptop's, so removing her last one
// shows the refusal (the mock has no sign-on links to keep her in).
const passkeys = new Map<string, Passkey[]>();

function seeded(userId: string): Passkey[] {
  const known = passkeys.get(userId);
  if (known) return known;
  const n = userId.slice(-2);
  const laptop: Passkey = {
    id: `0193a5d0-0000-7000-8000-0000000c00${n}`,
    name: 'MacBook',
    createdAt: '2026-11-20T09:00:00Z',
    lastUsedAt: '2026-11-27T08:30:00Z',
  };
  const phone: Passkey = {
    id: `0193a5d0-0000-7000-8000-0000000d00${n}`,
    name: 'iPhone',
    createdAt: '2026-11-21T09:00:00Z',
  };
  const list = userId.endsWith('3') ? [laptop] : [laptop, phone];
  passkeys.set(userId, list);
  return list;
}

// The signed-in person, whom /me/passkeys answers for.
const me = () => mockAccounts()[0]?.id ?? '';

function remove(userId: string, passkeyId: string) {
  const list = seeded(userId);
  if (!list.some((p) => p.id === passkeyId)) return 404;
  if (list.length === 1) return 409;
  passkeys.set(
    userId,
    list.filter((p) => p.id !== passkeyId),
  );
  mockRealtime.emit(`user:${userId}`, { type: 'passkey.removed', userId });
  return 204;
}

/** Forgets the removals, after each test. */
export function resetPasskeyMock() {
  passkeys.clear();
}

export const passkeyHandlers = [
  http.get('/me/passkeys', ({ response }) => response(200).json({ items: seeded(me()) })),
  http.delete('/me/passkeys/{passkeyId}', ({ params, response }) => {
    const status = remove(me(), params.passkeyId);
    if (status === 204) return response(204).empty();
    return response('default').json(problem(status), { status });
  }),
  http.get('/users/{userId}/passkeys', ({ params, response }) =>
    response(200).json({ items: seeded(params.userId) }),
  ),
  http.delete('/users/{userId}/passkeys/{passkeyId}', ({ params, response }) => {
    const status = remove(params.userId, params.passkeyId);
    if (status === 204) return response(204).empty();
    return response('default').json(problem(status), { status });
  }),
];
