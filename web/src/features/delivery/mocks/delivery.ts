// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { id, me } from '../../chat/mocks/chatState';
import { http } from '../../../mocks/http';
import { mockRealtime } from '../../../mocks/realtime';
import { notifyState, viewSettings } from '../../notify/mocks/notifyState';
import { problem } from '../../../mocks/problem';

// The notify mock's web push and digest: the server offers both, keeps
// subscriptions and sends nothing. The confirmation mail's token is kept
// in notifyState.digestToken, where a test or the demo reads it.

/** A valid P-256 point, so a browser in mock mode can subscribe. */
const mockPublicKey =
  'BEl62iUYgUivxIkv69yViEuiBIa-Ib9-SkvMeAtA3LFgDzkrxZJjSgSnfckjBJuBkr3qBUYIHBQFLXYp5Nksh8U';

function changed() {
  mockRealtime.emit(`user:${me()}`, { type: 'notification-settings.changed' });
}

const settingsOf = () => viewSettings();

// The server's limit of test pushes (internal/app/limits).
const testPushesPerMinute = 5;
const testPushWindow = 60_000;

export const deliveryHandlers = [
  http.get('/notifications/delivery', ({ response }) =>
    response(200).json({ push: true, publicKey: mockPublicKey, mail: true }),
  ),
  http.put('/me/push', ({ response }) => {
    notifyState.settings.push = true;
    changed();
    return response(200).json(settingsOf());
  }),
  http.delete('/me/push', ({ response }) => {
    notifyState.settings.push = false;
    changed();
    return response(200).json(settingsOf());
  }),
  http.put('/me/push/delay', async ({ request, response }) => {
    notifyState.settings.pushDelay = (await request.json()).delay;
    changed();
    return response(200).json(settingsOf());
  }),
  // Every browser the mock knows took the test push; a sixth within a
  // minute is refused, as the server does.
  http.post('/me/push/test', ({ response }) => {
    const now = Date.now();
    notifyState.testPushes = notifyState.testPushes.filter((at) => now - at < testPushWindow);
    if (notifyState.testPushes.length >= testPushesPerMinute)
      return response(429).json(problem(429));
    notifyState.testPushes.push(now);
    return response(200).json({
      items: [...notifyState.subscriptions]
        .reverse()
        .map((s) => ({ subscriptionId: s.id, status: 'ok' as const })),
    });
  }),
  http.get('/me/push-subscriptions', ({ response }) =>
    response(200).json({ items: [...notifyState.subscriptions].reverse() }),
  ),
  http.post('/me/push-subscriptions', async ({ request, response }) => {
    const body = await request.json();
    const now = new Date().toISOString();
    const known = notifyState.subscriptions.find((s) => s.endpoint === body.endpoint);
    const saved = known
      ? Object.assign(known, { renewedAt: now })
      : { id: id(), endpoint: body.endpoint, createdAt: now, renewedAt: now };
    if (!known) notifyState.subscriptions.push(saved);
    changed();
    return response(200).json(saved);
  }),
  http.delete('/me/push-subscriptions/{subscriptionId}', ({ params, response }) => {
    const before = notifyState.subscriptions.length;
    notifyState.subscriptions = notifyState.subscriptions.filter(
      (s) => s.id !== params.subscriptionId,
    );
    if (notifyState.subscriptions.length === before)
      return response('default').json(problem(404, ''), { status: 404 });
    changed();
    return response(204).empty();
  }),
  http.put('/me/digest', async ({ request, response }) => {
    const { hour, missed } = await request.json();
    const digest = notifyState.settings.digest;
    if (hour === undefined && (missed ?? 'off') === 'off')
      return response('default').json(problem(422, ''), { status: 422 });
    notifyState.settings.digest = {
      enabled: hour !== undefined,
      ...(hour === undefined ? {} : { hour }),
      ...(missed && missed !== 'off' ? { missed } : {}),
      confirmed: digest.confirmed,
    };
    if (!digest.confirmed) notifyState.digestToken = id();
    changed();
    return response(200).json(settingsOf());
  }),
  http.delete('/me/digest', ({ response }) => {
    notifyState.settings.digest = {
      enabled: false,
      confirmed: notifyState.settings.digest.confirmed,
    };
    changed();
    return response(200).json(settingsOf());
  }),
  http.post('/me/digest/confirm', async ({ request, response }) => {
    const { token } = await request.json();
    if (!notifyState.digestToken || token !== notifyState.digestToken)
      return response('default').json(
        problem(422, 'token: not valid, expired or for another address'),
        { status: 422 },
      );
    notifyState.digestToken = undefined;
    notifyState.settings.digest = { ...notifyState.settings.digest, confirmed: true };
    changed();
    return response(200).json(settingsOf());
  }),
];
