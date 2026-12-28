// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { http, HttpResponse } from 'msw';

import { server } from '../../../mocks/server';
import { notifyState } from '../../notify/mocks/notifyState';
import { endPush } from './endPush';

const mine = 'https://push.example.org/mine';
const stored = (endpoint: string) => ({
  id: endpoint,
  endpoint,
  createdAt: '2026-11-01T08:00:00Z',
  renewedAt: '2026-11-20T08:00:00Z',
});
const endpoints = () => notifyState.subscriptions.map((s) => s.endpoint);

/** A build's browser that is subscribed; whether it unsubscribed. */
function subscribed() {
  const unsubscribe = vi.fn(() => Promise.resolve(true));
  const sub = {
    endpoint: mine,
    toJSON: () => ({ keys: { p256dh: 'p', auth: 'a' } }),
    unsubscribe,
  };
  const registration = {
    addEventListener: vi.fn(),
    // The page asks for it each time the tab is shown, in later files too.
    update: () => Promise.resolve(),
    pushManager: { getSubscription: () => Promise.resolve(sub) },
  };
  vi.stubEnv('PROD', true);
  vi.stubGlobal('PushManager', vi.fn());
  vi.stubGlobal('Notification', { permission: 'granted' });
  Object.defineProperty(navigator, 'serviceWorker', {
    configurable: true,
    value: {
      controller: null,
      register: () => Promise.resolve(registration),
      ready: Promise.resolve(registration),
      addEventListener: vi.fn(),
    },
  });
  notifyState.subscriptions = [stored(mine), stored('https://push.example.org/phone')];
  return unsubscribe;
}

afterEach(() => {
  Reflect.deleteProperty(navigator, 'serviceWorker');
});

test('a sign-out ends push in this browser alone, on the server and in the browser', async () => {
  const unsubscribe = subscribed();
  const step = await endPush(false);
  expect(endpoints()).toEqual(['https://push.example.org/phone']);
  expect(unsubscribe).not.toHaveBeenCalled();
  await step.signedOut();
  expect(unsubscribe).toHaveBeenCalledOnce();
});

test('a sign-out everywhere ends push in every browser', async () => {
  subscribed();
  await endPush(true);
  expect(endpoints()).toEqual([]);
});

test('a sign-out that fails keeps push in this browser', async () => {
  const unsubscribe = subscribed();
  await (await endPush(false)).stillSignedIn();
  expect(endpoints()).toContain(mine);
  expect(unsubscribe).not.toHaveBeenCalled();
});

test('the browser unsubscribes also when the server cannot be reached', async () => {
  const unsubscribe = subscribed();
  server.use(http.all('/api/v1/me/push-subscriptions', () => HttpResponse.error()));
  await (await endPush(false)).signedOut();
  expect(unsubscribe).toHaveBeenCalledOnce();
});
